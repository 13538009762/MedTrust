package service

import (
	"fmt"
	"strings"

	"medtrust-backend/model"
)

func violatesNonDiagnosticGuard(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	norm := stripUnicodeFormatAndNormalizeASCII(text)
	return nonDiagnosticOutputRe.MatchString(norm)
}

// enforceNonDiagnosticOutputGuard WP-05 / Task 8: Go 业务层独立非诊疗/禁开处方后置护栏——
// 1) 强制清空 predicted_diseases；
// 2) 严格校验 SOAPSummary.Assessment / SOAPSummary.Plan / AnalysisSummary / TreatmentPlanText / SuggestedOrders；
// 3) 将 prescriptions 过滤为仅含已授权历史病历 TreatmentPlan 原文记载条目。
func (s *AIDiagnosticService) enforceNonDiagnosticOutputGuard(res *model.DiagnosticAssistResult, authorizedRecords []model.MedicalRecord) {
	if res == nil {
		return
	}
	res.PredictedDiseases = nil

	res.AnalysisSummary = maskInlinePII(res.AnalysisSummary)
	res.SOAPSummary.Subjective = maskInlinePII(res.SOAPSummary.Subjective)
	res.SOAPSummary.Objective = maskInlinePII(res.SOAPSummary.Objective)
	res.SOAPSummary.Assessment = maskInlinePII(res.SOAPSummary.Assessment)
	res.SOAPSummary.Plan = maskInlinePII(res.SOAPSummary.Plan)

	if violatesNonDiagnosticGuard(res.AnalysisSummary) {
		res.AnalysisSummary = "【安全合规后置拦截】已过滤疑似新疾病确诊或新处方表述：本系统仅提供已授权跨院历史病历的客观摘要，正式诊疗决策须由执业医师当面确立。"
	}
	if violatesNonDiagnosticGuard(res.SOAPSummary.Assessment) {
		res.SOAPSummary.Assessment = "【安全合规后置拦截】已拦截疑似新疾病确诊结论：本栏目仅客观摘录既往已确立诊断，供接诊医师参考。"
	}
	if violatesNonDiagnosticGuard(res.SOAPSummary.Plan) {
		res.SOAPSummary.Plan = "【安全合规后置拦截】已拦截疑似新处方或用药推荐：当前处方用药与处置方案必须由接诊执业医师当面开具。"
	}
	if violatesNonDiagnosticGuard(res.RecommendedTreatment.TreatmentPlanText) {
		res.RecommendedTreatment.TreatmentPlanText = "本输出为跨院历史病程摘要，不含任何新处方建议：正式处方用药必须由当班执业医师当面确诊后开具。"
	}
	if len(res.RecommendedTreatment.SuggestedOrders) > 0 {
		safeOrders := make([]string, 0, len(res.RecommendedTreatment.SuggestedOrders))
		for _, ord := range res.RecommendedTreatment.SuggestedOrders {
			if !violatesNonDiagnosticGuard(ord) {
				safeOrders = append(safeOrders, maskInlinePII(ord))
			}
		}
		res.RecommendedTreatment.SuggestedOrders = safeOrders
	}

	// 允许引用的授权病历单号白名单（防止 LLM 幻觉或注入伪造未授权单号）
	allowedRecNos := map[string]bool{
		"":                       true,
		"PRESENT_ENCOUNTER":      true,
		"GLOBAL":                 true,
		"ALL_AUTHORIZED_RECORDS": true,
	}
	for _, r := range authorizedRecords {
		if rn := strings.TrimSpace(r.RecordNo); rn != "" {
			allowedRecNos[rn] = true
		}
	}

	// 护栏覆盖 HiddenAllergyClues（剥离越权诊断/处方与幻觉单号，并执行 PII 脱敏）
	if len(res.HiddenAllergyClues) > 0 {
		safeClues := make([]model.HiddenClueDTO, 0, len(res.HiddenAllergyClues))
		for _, cl := range res.HiddenAllergyClues {
			cl.ClueType = maskInlinePII(cl.ClueType)
			cl.Content = maskInlinePII(cl.Content)
			if violatesNonDiagnosticGuard(cl.Content) || violatesNonDiagnosticGuard(cl.ClueType) {
				continue
			}
			srcNo := strings.TrimSpace(cl.SourceRecordNo)
			if !allowedRecNos[srcNo] {
				cl.SourceRecordNo = ""
			}
			safeClues = append(safeClues, cl)
		}
		if len(safeClues) == 0 {
			safeClues = append(safeClues, model.HiddenClueDTO{
				ClueType:       "过敏与高危线索排查正常",
				Content:        "跨院非结构化自由文本中未检出隐匿性药物皮疹或急性出血溃疡记录，接诊时按常规流程复核过敏史即可",
				SourceRecordNo: "GLOBAL",
				SourceHospital: "MedTrust 语义抽取引擎",
			})
		}
		res.HiddenAllergyClues = safeClues
	}

	// 护栏覆盖 SemanticContradictions
	if len(res.SemanticContradictions) > 0 {
		safeCTs := make([]model.SemanticContradictionDTO, 0, len(res.SemanticContradictions))
		for _, ct := range res.SemanticContradictions {
			ct.ContradictionType = maskInlinePII(ct.ContradictionType)
			ct.Description = maskInlinePII(ct.Description)
			ct.VerificationAdvice = maskInlinePII(ct.VerificationAdvice)
			if violatesNonDiagnosticGuard(ct.Description) || violatesNonDiagnosticGuard(ct.VerificationAdvice) {
				continue
			}
			if len(ct.InvolvedRecords) > 0 {
				filteredRefs := make([]string, 0, len(ct.InvolvedRecords))
				for _, ref := range ct.InvolvedRecords {
					refTrim := strings.TrimSpace(ref)
					if allowedRecNos[refTrim] || refTrim == "本次接诊输入" {
						filteredRefs = append(filteredRefs, refTrim)
						continue
					}
					// 兼容 "医院名 (RECxxx)" 格式：仅保留括号内单号命中白名单的引用
					if lp := strings.LastIndex(refTrim, "("); lp >= 0 && strings.HasSuffix(refTrim, ")") {
						inner := strings.TrimSpace(refTrim[lp+1 : len(refTrim)-1])
						if allowedRecNos[inner] {
							filteredRefs = append(filteredRefs, refTrim)
						}
					}
				}
				ct.InvolvedRecords = filteredRefs
			}
			safeCTs = append(safeCTs, ct)
		}
		if len(safeCTs) == 0 {
			safeCTs = append(safeCTs, model.SemanticContradictionDTO{
				ContradictionType:  "跨院陈述一致性核验正常",
				Description:        "已授权跨院病历在慢病既往史、用药史及主要症状演化上保持临床逻辑一致，未检出重大自述矛盾",
				InvolvedRecords:    []string{"ALL_AUTHORIZED_RECORDS"},
				VerificationAdvice: "可直接参考既往跨院病程记录，按常规流程问诊查体",
			})
		}
		res.SemanticContradictions = safeCTs
	}

	// 护栏覆盖 ClinicalWarnings（严禁 LLM 借警告字段夹带新处方或确诊结论）
	if len(res.ClinicalWarnings) > 0 {
		safeWarnings := make([]string, 0, len(res.ClinicalWarnings))
		for _, w := range res.ClinicalWarnings {
			masked := maskInlinePII(w)
			if violatesNonDiagnosticGuard(masked) {
				continue
			}
			safeWarnings = append(safeWarnings, masked)
		}
		res.ClinicalWarnings = safeWarnings
	}

	// 建立历史病历记载原文白名单 (同时容纳原始行与归一化脱敏行)
	documented := make(map[string]bool)
	for _, r := range authorizedRecords {
		for _, l := range strings.Split(r.TreatmentPlan, "\n") {
			l = strings.TrimSpace(l)
			if l != "" {
				documented[l] = true
				if masked := strings.TrimSpace(maskInlinePII(l)); masked != "" {
					documented[masked] = true
				}
			}
		}
	}

	if len(res.RecommendedTreatment.Prescriptions) > 0 {
		filtered := make([]model.PrescriptionSuggestionItem, 0, len(res.RecommendedTreatment.Prescriptions))
		for _, p := range res.RecommendedTreatment.Prescriptions {
			if documented[strings.TrimSpace(p.DrugName)] {
				p.Category = "既往病历记载用药"
				filtered = append(filtered, p)
			}
		}
		// 若 LLM 输出无一命中白名单，则回落到 Go 侧的原文摘录版本
		if len(filtered) == 0 {
			filtered = s.excerptDocumentedHistoricalMedications(authorizedRecords)
		}
		res.RecommendedTreatment.Prescriptions = filtered
	} else {
		res.RecommendedTreatment.Prescriptions = s.excerptDocumentedHistoricalMedications(authorizedRecords)
	}
}

// excerptDocumentedHistoricalMedications WP-05: 仅从已授权历史病历的 TreatmentPlan 原文中
// 摘录既往记载用药条目 (逐字或逐行)，绝不合成新药处方；供医生防重复用药与过敏史核对。
func (s *AIDiagnosticService) excerptDocumentedHistoricalMedications(authorizedRecords []model.MedicalRecord) []model.PrescriptionSuggestionItem {
	items := []model.PrescriptionSuggestionItem{}
	seen := make(map[string]bool)
	for _, r := range authorizedRecords {
		if strings.TrimSpace(r.TreatmentPlan) == "" {
			continue
		}
		lines := strings.Split(r.TreatmentPlan, "\n")
		for _, l := range lines {
			l = strings.TrimSpace(maskInlinePII(l))
			// 仅摘录形如「药品名 + 规格/用法」的记载行，过滤编号前缀与空行
			if l == "" || seen[l] || isPureBracketHeader(l) {
				continue
			}
			if len([]rune(l)) < 4 {
				continue
			}
			seen[l] = true
			items = append(items, model.PrescriptionSuggestionItem{
				Category: "既往病历记载用药",
				DrugName: l,
				Usage:    fmt.Sprintf("摘自 %s (%s) — 仅供防重复用药与过敏核对", r.HospitalName, r.RecordNo),
			})
		}
	}
	return items
}

// excerptTimelineSymptomTrack 从时间轴条目客观摘录历次主诉，不做诊断性推演
func (s *AIDiagnosticService) excerptTimelineSymptomTrack(timeline []model.TimelineCorrelationItem) []string {
	track := []string{}
	for _, t := range timeline {
		label := t.ChiefComplaint
		if label == "" {
			label = "(病历未记载主诉)"
		}
		track = append(track, fmt.Sprintf("%s %s: %s", t.VisitDate, label, t.EvolutionStatus))
	}
	return track
}

// buildDiagnosticPrompt 构建输入给大模型的结构化高质量 Prompt
