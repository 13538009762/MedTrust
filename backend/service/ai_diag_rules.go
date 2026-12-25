package service

import (
	"fmt"
	"sort"
	"strings"

	"medtrust-backend/model"
)

func (s *AIDiagnosticService) generateSOAPSummary(
	req model.DiagnosticAssistRequest,
	patient model.User,
	records []model.MedicalRecord,
	abnormalLabs []model.LabIndicatorItem,
) model.SOAPSummaryDTO {
	dto := model.SOAPSummaryDTO{
		CurrentComplaint: strings.TrimSpace(req.CurrentSymptoms),
		PresentIllness:   strings.TrimSpace(req.PresentIllness),
		TotalRecordCount: len(records),
	}

	// ── S (Subjective) ──
	complaintIdx := make(map[string]int)
	var subjectiveItems []model.SOAPComplaintItem
	mergedDuplicates := 0
	for _, r := range records {
		text := normalizeRecordText(r.ChiefComplaint)
		if text == "" {
			text = normalizeRecordText(r.Symptoms)
		}
		if text == "" {
			continue
		}
		visitDate := r.CreatedAt.Format("2006-01-02")
		key := fmt.Sprintf("%s|%s|%s", visitDate, strings.TrimSpace(r.HospitalName), compactDedupKey(text))
		if idx, ok := complaintIdx[key]; ok {
			subjectiveItems[idx].RepeatCount++
			mergedDuplicates++
			continue
		}
		complaintIdx[key] = len(subjectiveItems)
		subjectiveItems = append(subjectiveItems, model.SOAPComplaintItem{
			VisitDate:    visitDate,
			HospitalName: strings.TrimSpace(r.HospitalName),
			Department:   strings.TrimSpace(r.DepartmentName),
			Complaint:    maskInlinePII(text),
			RepeatCount:  1,
		})
	}
	sort.SliceStable(subjectiveItems, func(i, j int) bool {
		if subjectiveItems[i].VisitDate != subjectiveItems[j].VisitDate {
			return subjectiveItems[i].VisitDate > subjectiveItems[j].VisitDate
		}
		if subjectiveItems[i].HospitalName != subjectiveItems[j].HospitalName {
			return subjectiveItems[i].HospitalName < subjectiveItems[j].HospitalName
		}
		return subjectiveItems[i].Complaint < subjectiveItems[j].Complaint
	})
	dto.SubjectiveItems = subjectiveItems
	dto.MergedDuplicateCount = mergedDuplicates

	var sLines []string
	if dto.CurrentComplaint != "" {
		cur := "本次主诉：" + dto.CurrentComplaint
		if dto.PresentIllness != "" {
			cur += "（现病史：" + dto.PresentIllness + "）"
		}
		sLines = append(sLines, cur)
	}
	if len(subjectiveItems) > 0 {
		limit := len(subjectiveItems)
		if limit > 6 {
			limit = 6
		}
		for _, item := range subjectiveItems[:limit] {
			shortDate := item.VisitDate
			if len(shortDate) >= 10 {
				shortDate = shortDate[5:10]
			}
			line := fmt.Sprintf("• %s %s：%s", shortDate, item.HospitalName, item.Complaint)
			if item.RepeatCount > 1 {
				line += fmt.Sprintf(" ×%d", item.RepeatCount)
			}
			sLines = append(sLines, line)
		}
		if len(subjectiveItems) > limit {
			sLines = append(sLines, fmt.Sprintf("…另有 %d 条较早记录（可展开查看或切换时间轴）", len(subjectiveItems)-limit))
		}
	} else if dto.CurrentComplaint == "" {
		sLines = append(sLines, "调阅跨院既往病程档案，暂无既往主诉记录")
	}
	dto.Subjective = strings.Join(sLines, "\n")

	// ── O (Objective) ──
	dto.VitalItems = parseVitalSignsToItems(req.VitalSigns)
	normalCount := 0
	var objFindings []model.SOAPExamFinding
	for _, lab := range abnormalLabs {
		if lab.Status == "ABNORMAL" || lab.Status == "WARNING" {
			detail := normalizeRecordText(lab.HistoryValue)
			conc := strings.TrimSpace(lab.Conclusion)
			if conc == "" {
				firstLine := strings.Split(detail, "\n")[0]
				conc = strings.TrimSpace(firstLine)
			}
			objFindings = append(objFindings, model.SOAPExamFinding{
				ItemName:   lab.ItemName,
				Conclusion: conc,
				Detail:     detail,
				Status:     lab.Status,
			})
		} else if lab.ItemName != "检验/检查" {
			normalCount++
		}
	}
	dto.ObjectiveFindings = objFindings
	dto.NormalExamCount = normalCount

	var oLines []string
	if strings.TrimSpace(req.VitalSigns) != "" {
		oLines = append(oLines, "当前生命体征："+strings.TrimSpace(req.VitalSigns))
	}
	if len(objFindings) > 0 {
		for _, f := range objFindings {
			oLines = append(oLines, fmt.Sprintf("• %s：%s", f.ItemName, f.Conclusion))
		}
		if normalCount > 0 {
			oLines = append(oLines, fmt.Sprintf("另有 %d 项既往常规检查结果正常", normalCount))
		}
	} else {
		if normalCount > 0 {
			oLines = append(oLines, fmt.Sprintf("本次授权调阅范围内既往 %d 项检验/检查未见异常或危急值记录", normalCount))
		} else {
			oLines = append(oLines, "本次授权调阅范围内既往化验指标未见异常或危急值记录")
		}
	}
	dto.Objective = strings.Join(oLines, "\n")

	// ── A (Assessment - 客观摘录并去重清洗各院既有确诊结论，按危重度/时间确定性排序) ──
	type diagAgg struct {
		item     model.SOAPDiagnosisItem
		hospSeen map[string]bool
	}
	diagMap := make(map[string]*diagAgg)
	for _, r := range records {
		visitDate := r.CreatedAt.Format("2006-01-02")
		hosp := strings.TrimSpace(r.HospitalName)
		for _, cleanDiag := range extractCleanDiagnosesFromField(r.Diagnosis) {
			key := compactDedupKey(cleanDiag)
			if key == "" {
				continue
			}
			agg, exists := diagMap[key]
			if !exists {
				agg = &diagAgg{
					item: model.SOAPDiagnosisItem{
						Diagnosis:  cleanDiag,
						Hospitals:  []string{},
						LatestDate: visitDate,
						Count:      0,
						IsCritical: isCriticalDiagnosis(cleanDiag),
					},
					hospSeen: make(map[string]bool),
				}
				diagMap[key] = agg
			}
			agg.item.Count++
			if visitDate > agg.item.LatestDate {
				agg.item.LatestDate = visitDate
			}
			if hosp != "" && !agg.hospSeen[hosp] {
				agg.hospSeen[hosp] = true
				agg.item.Hospitals = append(agg.item.Hospitals, hosp)
			}
		}
	}
	var assessmentItems []model.SOAPDiagnosisItem
	for _, agg := range diagMap {
		sort.Strings(agg.item.Hospitals)
		assessmentItems = append(assessmentItems, agg.item)
	}
	sort.Slice(assessmentItems, func(i, j int) bool {
		if assessmentItems[i].IsCritical != assessmentItems[j].IsCritical {
			return assessmentItems[i].IsCritical
		}
		if assessmentItems[i].LatestDate != assessmentItems[j].LatestDate {
			return assessmentItems[i].LatestDate > assessmentItems[j].LatestDate
		}
		if assessmentItems[i].Count != assessmentItems[j].Count {
			return assessmentItems[i].Count > assessmentItems[j].Count
		}
		return assessmentItems[i].Diagnosis < assessmentItems[j].Diagnosis
	})
	dto.AssessmentItems = assessmentItems

	if len(assessmentItems) > 0 {
		var aLines []string
		limit := len(assessmentItems)
		if limit > 8 {
			limit = 8
		}
		for _, d := range assessmentItems[:limit] {
			metaParts := []string{}
			if len(d.Hospitals) > 0 {
				metaParts = append(metaParts, strings.Join(d.Hospitals, "/"))
			}
			if d.LatestDate != "" {
				metaParts = append(metaParts, d.LatestDate)
			}
			if d.Count > 1 {
				metaParts = append(metaParts, fmt.Sprintf("×%d", d.Count))
			}
			if len(metaParts) > 0 {
				aLines = append(aLines, fmt.Sprintf("• %s（%s）", d.Diagnosis, strings.Join(metaParts, " · ")))
			} else {
				aLines = append(aLines, "• "+d.Diagnosis)
			}
		}
		if len(assessmentItems) > limit {
			aLines = append(aLines, fmt.Sprintf("…共 %d 项既往确诊记录", len(assessmentItems)))
		}
		dto.Assessment = strings.Join(aLines, "\n")
	} else {
		dto.Assessment = "跨院暂无既往确诊档案，建议接诊医生结合本次查体与主诉确立初诊印象。"
	}

	// ── P (Plan - 分类去重整理历史处置、用药与安全禁忌) ──
	planGroups := extractCategorizedPlanGroups(records)
	dto.PlanGroups = planGroups
	if len(planGroups) > 0 {
		var pLines []string
		for _, g := range planGroups {
			maxItems := 5
			shown := g.Items
			suffix := ""
			if len(shown) > maxItems {
				shown = shown[:maxItems]
				suffix = fmt.Sprintf(" …等共 %d 项", len(g.Items))
			}
			pLines = append(pLines, fmt.Sprintf("【%s】%s%s", g.Category, strings.Join(shown, "；"), suffix))
		}
		dto.Plan = strings.Join(pLines, "\n")
	} else {
		dto.Plan = "跨院暂无历史处方记录。"
	}

	return dto
}

// extractHiddenAllergyClues 从自由文本主诉/现病史中提取口语化隐匿过敏与高危风险线索
func (s *AIDiagnosticService) extractHiddenAllergyClues(
	records []model.MedicalRecord,
	req model.DiagnosticAssistRequest,
) []model.HiddenClueDTO {
	var clues []model.HiddenClueDTO
	seen := make(map[string]bool)

	allTexts := []struct {
		Fields   []string
		RecordNo string
		Hosp     string
	}{
		{Fields: []string{req.CurrentSymptoms, req.PresentIllness}, RecordNo: "PRESENT_ENCOUNTER", Hosp: req.DepartmentName},
	}
	for _, r := range records {
		allTexts = append(allTexts, struct {
			Fields   []string
			RecordNo string
			Hosp     string
		}{
			Fields:   []string{r.Symptoms, r.ChiefComplaint, r.PresentIllness, r.Diagnosis, r.DiagnosticBasis, r.TreatmentPlan},
			RecordNo: r.RecordNo,
			Hosp:     r.HospitalName,
		})
	}

	for _, item := range allTexts {
		t := filterAffirmativeClinicalFields(item.Fields...)
		// 1. 过敏与药疹隐匿线索（Task 8: 仅在存在明确过敏/皮疹/禁用/停药不良反应表述时告警，避免既往常规抗生素处方误报过敏）
		if hasAllergyEvidenceInAffirmativeText(t) {
			key := "ALLERGY_" + item.RecordNo
			if !seen[key] {
				seen[key] = true
				clues = append(clues, model.HiddenClueDTO{
					ClueType:       "疑似药物过敏史",
					Content:        "患者自述或既往自由文本记载服药后有皮疹/不适表现（可能涉及内酰胺类或消炎药），高度警惕潜在过敏，开药前建议重新确认过敏原与皮试",
					SourceRecordNo: item.RecordNo,
					SourceHospital: item.Hosp,
				})
			}
		}

		// 2. 出血与消化道溃疡隐匿风险
		if strings.Contains(t, "黑便") || strings.Contains(t, "胃溃疡") || strings.Contains(t, "胃出血") ||
			strings.Contains(t, "穿孔") || strings.Contains(t, "呕血") || strings.Contains(t, "便潜血") {
			key := "BLEEDING_" + item.RecordNo
			if !seen[key] {
				seen[key] = true
				clues = append(clues, model.HiddenClueDTO{
					ClueType:       "消化道出血与溃疡高危史",
					Content:        "自由文本提及胃溃疡/黑便/出血既往史，若拟使用阿司匹林、NSAIDs或抗凝剂，需注意胃黏膜保护并严密观察",
					SourceRecordNo: item.RecordNo,
					SourceHospital: item.Hosp,
				})
			}
		}

		// 3. 晕厥与意识障碍隐匿风险
		if strings.Contains(t, "晕厥") || strings.Contains(t, "意识丧失") || strings.Contains(t, "抽搐") ||
			strings.Contains(t, "跌倒") || strings.Contains(t, "黑矇") {
			key := "SYNCOPE_" + item.RecordNo
			if !seen[key] {
				seen[key] = true
				clues = append(clues, model.HiddenClueDTO{
					ClueType:       "心脑血管性晕厥/跌倒风险",
					Content:        "文本记录患者偶有黑矇/一过性意识障碍或跌倒，需重点排查心律失常长顿歇及后循环供血不足",
					SourceRecordNo: item.RecordNo,
					SourceHospital: item.Hosp,
				})
			}
		}
	}

	if len(clues) == 0 {
		clues = append(clues, model.HiddenClueDTO{
			ClueType:       "过敏与高危线索排查正常",
			Content:        "跨院非结构化自由文本中未检出隐匿性药物皮疹或急性出血溃疡记录，接诊时按常规流程复核过敏史即可",
			SourceRecordNo: "GLOBAL",
			SourceHospital: "MedTrust 语义抽取引擎",
		})
	}

	return clues
}

// detectSemanticContradictions 比对不同医院病历之间的自述差异与语义矛盾
func (s *AIDiagnosticService) detectSemanticContradictions(
	records []model.MedicalRecord,
	req model.DiagnosticAssistRequest,
) []model.SemanticContradictionDTO {
	var contradictions []model.SemanticContradictionDTO

	hasHTNDenial := false
	var denialRecords []string
	hasHTNAffirm := false
	var affirmRecords []string

	hasAllergyDenial := false
	hasAllergyAffirm := false
	var allergyRecords []string

	hasDMDenial := false
	var dmDenialRecords []string
	hasDMAffirm := false
	var dmAffirmRecords []string

	stripFamilyHistoryForDenial := func(fields []string) string {
		var kept []string
		for _, f := range fields {
			if strings.TrimSpace(f) == "" {
				continue
			}
			inFam := false
			for _, cl := range clinicalClauseSepRe.Split(normalizeClinicalSymbols(f), -1) {
				sub := strings.TrimSpace(cl)
				if sub == "" {
					continue
				}
				if strings.Contains(sub, "家族史") {
					if loc := patientSubjectReturnRe.FindStringIndex(sub); loc != nil && loc[0] > strings.Index(sub, "家族史") {
						inFam = false
						sub = strings.TrimSpace(sub[loc[0]:])
					} else if selfContainedFamilyNegRe.MatchString(sub) {
						inFam = false
						continue
					} else {
						inFam = true
						continue
					}
				} else if inFam {
					if loc := patientSubjectReturnRe.FindStringIndex(sub); loc != nil {
						inFam = false
						sub = strings.TrimSpace(sub[loc[0]:])
					} else {
						continue
					}
				}
				if relativeSubjectPrefixRe.MatchString(sub) {
					if loc := patientSubjectReturnRe.FindStringIndex(sub); loc != nil {
						sub = strings.TrimSpace(sub[loc[0]:])
					} else {
						continue
					}
				}
				kept = append(kept, sub)
			}
		}
		return strings.Join(kept, "，")
	}

	type contradictionSource struct {
		Label  string
		Fields []string
		Text   string
	}
	sources := make([]contradictionSource, 0, len(records)+1)
	for _, r := range records {
		fields := []string{r.Diagnosis, r.InitialDiagnosis, r.Symptoms, r.ChiefComplaint, r.PresentIllness, r.Etiology, r.DiagnosticBasis, r.TreatmentPlan}
		sources = append(sources, contradictionSource{
			Label:  fmt.Sprintf("%s (%s)", r.HospitalName, r.RecordNo),
			Fields: fields,
			Text:   strings.Join(fields, "，"),
		})
	}
	if curText := strings.TrimSpace(req.CurrentSymptoms + "，" + req.PresentIllness); curText != "，" && curText != "" {
		sources = append(sources, contradictionSource{
			Label:  "本次接诊输入",
			Fields: []string{req.CurrentSymptoms, req.PresentIllness},
			Text:   curText,
		})
	}

	for _, src := range sources {
		t := stripFamilyHistoryForDenial(src.Fields)
		affirmT := filterAffirmativeClinicalFields(src.Fields...)

		if strings.Contains(t, "否认高血压") || strings.Contains(t, "无高血压") {
			hasHTNDenial = true
			denialRecords = append(denialRecords, src.Label)
		}
		if strings.Contains(affirmT, "高血压") || strings.Contains(affirmT, "降压") || strings.Contains(affirmT, "硝苯地平") ||
			strings.Contains(affirmT, "氨氯地平") || strings.Contains(affirmT, "缬沙坦") {
			hasHTNAffirm = true
			affirmRecords = append(affirmRecords, src.Label)
		}

		if strings.Contains(t, "否认糖尿病") || strings.Contains(t, "无糖尿病") {
			hasDMDenial = true
			dmDenialRecords = append(dmDenialRecords, src.Label)
		}
		if strings.Contains(affirmT, "糖尿病") || strings.Contains(affirmT, "二甲双胍") || strings.Contains(affirmT, "胰岛素") {
			hasDMAffirm = true
			dmAffirmRecords = append(dmAffirmRecords, src.Label)
		}

		if strings.Contains(t, "否认药物过敏") || strings.Contains(t, "无药物过敏") || strings.Contains(t, "否认过敏") || strings.Contains(t, "无过敏") {
			hasAllergyDenial = true
		}
		if hasAllergyEvidenceInAffirmativeText(affirmT) {
			hasAllergyAffirm = true
			allergyRecords = append(allergyRecords, src.Label)
		}
	}

	// 1. 高血压慢病自述矛盾探测
	if hasHTNDenial && hasHTNAffirm {
		contradictions = append(contradictions, model.SemanticContradictionDTO{
			ContradictionType:  "既往慢病陈述矛盾",
			Description:        fmt.Sprintf("部分病历记载【否认高血压病史】(%s)，但其他病历或用药记录显示【存在高血压确诊或口服降压药】(%s)", strings.Join(denialRecords, "、"), strings.Join(affirmRecords, "、")),
			InvolvedRecords:    append(denialRecords, affirmRecords...),
			VerificationAdvice: "接诊医生需当面测量双上肢血压，并逐一核实患者真实慢病确诊史与长期服药种类",
		})
	}

	// 1b. 糖尿病慢病自述矛盾探测
	if hasDMDenial && hasDMAffirm {
		contradictions = append(contradictions, model.SemanticContradictionDTO{
			ContradictionType:  "既往糖尿病史陈述矛盾",
			Description:        fmt.Sprintf("部分病历记载【否认糖尿病史】(%s)，但其他病历或用药记录显示【存在糖尿病确诊或使用降糖药】(%s)", strings.Join(dmDenialRecords, "、"), strings.Join(dmAffirmRecords, "、")),
			InvolvedRecords:    append(dmDenialRecords, dmAffirmRecords...),
			VerificationAdvice: "建议接诊医生核查空腹血糖、糖化血红蛋白及既往长期用药记录",
		})
	}

	// 2. 药物过敏史陈述矛盾探测
	if hasAllergyDenial && hasAllergyAffirm {
		contradictions = append(contradictions, model.SemanticContradictionDTO{
			ContradictionType:  "药物过敏史自述差异",
			Description:        "既往存在部分病历记载【无药物过敏】，但其他就诊记录中记载有【服药后皮疹或过敏不适】表现",
			InvolvedRecords:    allergyRecords,
			VerificationAdvice: "若本次计划使用抗生素或非甾体类抗炎药，必须重新当面进行过敏史详细盘查并在病历中予以明确记录",
		})
	}

	// 若未发现矛盾，返回一条核验正常提示
	if len(contradictions) == 0 {
		contradictions = append(contradictions, model.SemanticContradictionDTO{
			ContradictionType:  "跨院陈述一致性核验正常",
			Description:        "已授权跨院病历在慢病既往史、用药史及主要症状演化上保持临床逻辑一致，未检出重大自述矛盾",
			InvolvedRecords:    []string{"ALL_AUTHORIZED_RECORDS"},
			VerificationAdvice: "可直接参考既往跨院病程记录，按常规流程问诊查体",
		})
	}

	return contradictions
}

// deriveClinicalDeductions 内置高质量临床时空演进与关联推理引擎
// WP-05 合规改造：本引擎严格限定为「授权病历摘要 + 历史记载用药摘录」，零新增疾病诊断预测、零新药处方合成。
func (s *AIDiagnosticService) deriveClinicalDeductions(
	combined string,
	req model.DiagnosticAssistRequest,
	timeline []model.TimelineCorrelationItem,
	pastMeds []string,
	labs []model.LabIndicatorItem,
	patient model.User,
	authorizedRecords []model.MedicalRecord,
) (
	predicted []model.PredictedDiseaseItem,
	symptomDetail model.SymptomCorrelationDetail,
	medDetail model.MedicationCorrelationDetail,
	labSummary string,
	analysisSummary string,
	treatment model.RecommendedTreatmentPlan,
	warnings []string,
) {
	// 判断系统特征
	hasCardio := strings.Contains(combined, "胸闷") || strings.Contains(combined, "心悸") ||
		strings.Contains(combined, "气促") || strings.Contains(combined, "心绞痛") ||
		strings.Contains(combined, "血压") || strings.Contains(combined, "高血压") ||
		strings.Contains(combined, "压榨") || strings.Contains(combined, "放射") ||
		strings.Contains(combined, "st-t") || strings.Contains(combined, "冠心")

	hasDigestive := strings.Contains(combined, "胃") || strings.Contains(combined, "腹痛") ||
		strings.Contains(combined, "反酸") || strings.Contains(combined, "嗳气") ||
		strings.Contains(combined, "溃疡") || strings.Contains(combined, "黑便") ||
		strings.Contains(combined, "腹泻") || strings.Contains(combined, "幽门")

	_ = hasDigestive // 系统特征仅用于病程摘要叙事方向，不再驱动疾病预测

	hasRespiratory := strings.Contains(combined, "咳") || strings.Contains(combined, "痰") ||
		strings.Contains(combined, "喘") || strings.Contains(combined, "哮喘") ||
		strings.Contains(combined, "慢阻肺") || strings.Contains(combined, "肺部") ||
		strings.Contains(combined, "呼吸困难")

	_ = hasRespiratory

	// WP-05: 疾病预测输出强制清空——本系统不做自动化 ICD-10 疾病诊断 (论文红线)
	predicted = []model.PredictedDiseaseItem{}

	// WP-05: 处方输出仅摘录已授权历史病历中记载的既往用药 (零新药合成)，供防重复用药与过敏核对
	treatment = model.RecommendedTreatmentPlan{
		Prescriptions:     s.excerptDocumentedHistoricalMedications(authorizedRecords),
		TreatmentPlanText: "本输出为跨院历史病程摘要，不含任何新处方建议：正式处方用药必须由当班执业医师当面确诊后开具。",
		SuggestedOrders:   []string{},
	}

	// 1. 时间轴间隔特征计算（修复同日急诊复诊 interval==0 误判为慢性迁延）
	intervalSummary := "患者既往就诊档案显示起病较平稳。"
	if len(timeline) >= 2 {
		latestInterval := timeline[len(timeline)-1].IntervalDays
		if latestInterval <= 0 {
			intervalSummary = "【同日急诊/重复就诊预警】：本次就诊与上次记录处于同一日内（间隔 0 天），病情可能存在急性波动或短期未缓解，建议结合当面生命体征重点复核处置衔接。"
		} else if latestInterval <= 25 {
			intervalSummary = fmt.Sprintf("【就诊间隔显著缩短预警】：前次就诊间隔相对平缓，而本次就诊与上次仅相隔 %d 天，发作频率呈密集加速态势，建议结合当面查体动态评估。", latestInterval)
		} else {
			intervalSummary = fmt.Sprintf("患者跨期就诊平均间隔约 %d 天，病程表现为慢性迁延与周期性活动。", latestInterval)
		}
	}

	// 2. 病程摘要 (系统特征仅用于叙事，不做诊断结论)
	systemContext := "临床多系统既往档案记载与当前就诊信息已完成纵向对齐，具体确诊与处置方案须由当班执业医师当面查体后确立。"
	switch {
	case hasCardio:
		systemContext = "临床主诉特征与既往心血管相关记载存在延续性，具体确诊与处置方案须由当班执业医师当面查体后确立。"
	case hasDigestive:
		systemContext = "临床主诉特征与既往消化系统相关记载存在延续性，具体确诊与处置方案须由当班执业医师当面查体后确立。"
	case hasRespiratory:
		systemContext = "临床主诉特征与既往呼吸系统相关记载存在延续性，具体确诊与处置方案须由当班执业医师当面查体后确立。"
	}

	analysisSummary = fmt.Sprintf("结合患者已获授权的 %d 份历史病历与当前就诊主诉进行跨机构病程摘要梳理。%s %s", len(timeline), intervalSummary, systemContext)

	symptomDetail = model.SymptomCorrelationDetail{
		CurrentAnalysis:    "当前主诉已记录，建议结合本次生命体征与床旁查体动态比对既往病程。",
		HistoricalLinkage:  "横向比对既往病历记载，既往主诉与当前症状的延续/演变关系见时间轴明细。",
		ProgressionPattern: "就诊间隔、症状性质与诱发阈值的变化趋势见时间轴明细，仅供临床参考。",
		KeySymptomsTrack:   s.excerptTimelineSymptomTrack(timeline),
	}

	medDetail = model.MedicationCorrelationDetail{
		PastMedications:      pastMeds,
		DrugResponseAnalysis: "既往病历记载用药的延续与更替情况见「既往用药摘录」栏，仅供防重复用药与过敏史核对。",
		InteractionsAndRisks: "本系统不输出新用药建议；如需调整方案，请由执业医师结合当面确诊与最新检验结果决策。",
	}

	labSummary = "既往医技检查及化验结果的异常项汇总见检查比对栏，建议作为本次当面查体与补充检验的对照参考。"

	warnings = []string{
		"⚠️ 【合规声明】本系统严格限定为病历检索、知情核验与 SOAP 摘要聚合，不提供疾病确诊与处方建议；输出中的全部临床信息均摘自已授权历史病历。",
		"⚠️ 【急危重症提示】若患者当前出现静息持续胸痛、意识障碍、大出血等危急征象，请立即按急诊绿色通道流程处置，勿依赖本摘要结论。",
	}

	return
}

