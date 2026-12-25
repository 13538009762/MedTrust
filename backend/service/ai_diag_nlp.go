package service

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"medtrust-backend/model"
)

var (
	inlinePhonePIIRegex    = regexp.MustCompile(`(^|[^\d])(1[3-9]\d)\d{4}(\d{4})([^\d]|$)`)
	inlineID18PIIRegex     = regexp.MustCompile(`(^|[^\d])(\d{6})(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])(\d{3}[\dXx])([^\d]|$)`)
	inlineID15PIIRegex     = regexp.MustCompile(`(^|[^\d])(\d{6})\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])(\d{3})([^\d]|$)`)
	leadingListMarkerRegex   = regexp.MustCompile(`^(?:\d+[.、．\)]\s*|[•·\-*]\s+)`)
	leadingBracketTagRegex   = regexp.MustCompile(`^【[^】]{1,40}】\s*`)
	diagSectionHeaderRegex   = regexp.MustCompile(`【(?:初步诊断|临床初步诊断评估|最终诊断|临床诊断|诊断|确诊)】`)
	vitalBPRegex             = regexp.MustCompile(`(?i)(?:血压|BP)\s*[:：]?\s*(\d{2,3}(?:\.\d+)?)\s*/\s*(\d{2,3}(?:\.\d+)?)`)
	vitalHRRegex             = regexp.MustCompile(`(?i)(?:心率|脉搏|HR)\s*[:：]?\s*(\d{2,3}(?:\.\d+)?)`)
	vitalTempRegex           = regexp.MustCompile(`(?i)(?:体温|(?:\bT\b))\s*[:：]?\s*(\d{2}(?:\.\d+)?)`)
	vitalSpO2Regex           = regexp.MustCompile(`(?i)(?:血氧(?:饱和度)?|SpO2)\s*[:：]?\s*(\d{2,3}(?:\.\d+)?)`)
)

func normalizeRecordText(raw string) string {
	if raw == "" {
		return ""
	}
	s := strings.ReplaceAll(raw, "\\r\\n", "\n")
	s = strings.ReplaceAll(s, "\\n", "\n")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSpace(s)
}

func maskInlinePII(text string) string {
	if text == "" {
		return ""
	}
	s := inlineID18PIIRegex.ReplaceAllString(text, "${1}${2}********${3}${4}")
	s = inlineID15PIIRegex.ReplaceAllString(s, "${1}${2}******${3}${4}")
	s = inlinePhonePIIRegex.ReplaceAllString(s, "${1}${2}****${3}${4}")
	return s
}

func isPureBracketHeader(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "【") && strings.HasSuffix(t, "】") && strings.Count(t, "【") == 1 && strings.Count(t, "】") == 1
}

func stripLeadingListMarker(line string) string {
	return strings.TrimSpace(leadingListMarkerRegex.ReplaceAllString(strings.TrimSpace(line), ""))
}

func compactDedupKey(s string) string {
	norm := normalizeRecordText(s)
	norm = strings.ToLower(norm)
	replacer := strings.NewReplacer(" ", "", "\t", "", "\n", "", "，", "", ",", "", "。", "", "；", "", ";", "", "：", "", ":", "", "（", "(", "）", ")")
	return replacer.Replace(norm)
}

func extractCleanDiagnosesFromField(rawDiag string) []string {
	s := maskInlinePII(normalizeRecordText(rawDiag))
	if s == "" {
		return nil
	}

	target := s
	if loc := diagSectionHeaderRegex.FindStringIndex(s); loc != nil {
		after := s[loc[1]:]
		if nextBracket := strings.Index(after, "【"); nextBracket >= 0 {
			after = after[:nextBracket]
		}
		target = strings.TrimSpace(after)
	} else {
		for leadingBracketTagRegex.MatchString(target) {
			target = strings.TrimSpace(leadingBracketTagRegex.ReplaceAllString(target, ""))
		}
	}

	if target == "" {
		return nil
	}

	splitter := regexp.MustCompile(`[；;\n]+`)
	parts := splitter.Split(target, -1)
	var out []string
	for _, p := range parts {
		item := strings.TrimSpace(p)
		item = strings.TrimRight(item, "。.;；,， ")
		item = stripLeadingListMarker(item)
		if item == "" {
			continue
		}
		// 过滤旧式自由文本中的非诊断操作提示语
		if strings.HasPrefix(item, "需跨院紧急调阅") || strings.HasPrefix(item, "建议结合临床") || strings.HasPrefix(item, "本记录已纳入") {
			continue
		}
		if idx := strings.Index(item, "需跨院紧急调阅"); idx > 0 {
			item = strings.TrimSpace(strings.TrimRight(item[:idx], "。.;；,， "))
		}
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

func isCriticalDiagnosis(diag string) bool {
	upper := strings.ToUpper(diag)
	keywords := []string{
		"心肌梗死", "AMI", "主动脉夹层", "休克", "不稳定型心绞痛", "心绞痛",
		"冠状动脉粥样硬化", "冠心病", "高血压 3级", "高血压3级", "高血压病III级",
		"很高危", "极高危", "乙型病毒性肝炎", "HBV", "HIV", "艾滋",
		"肺结核", "严重过敏", "恶性肿瘤", "消化道出血",
	}
	for _, kw := range keywords {
		if strings.Contains(upper, strings.ToUpper(kw)) {
			return true
		}
	}
	return false
}

func parseVitalSignsToItems(raw string) []model.SOAPVitalItem {
	s := normalizeRecordText(raw)
	if s == "" {
		return nil
	}
	var items []model.SOAPVitalItem

	if m := vitalBPRegex.FindStringSubmatch(s); len(m) == 3 {
		sbp, err1 := strconv.ParseFloat(m[1], 64)
		dbp, err2 := strconv.ParseFloat(m[2], 64)
		status := "NORMAL"
		if err1 == nil && err2 == nil {
			if sbp >= 180 || dbp >= 120 || sbp < 90 || dbp < 60 {
				status = "ABNORMAL"
			} else if sbp >= 130 || dbp >= 80 {
				status = "ELEVATED"
			}
		}
		items = append(items, model.SOAPVitalItem{
			Label:  "血压",
			Value:  fmt.Sprintf("%s/%s mmHg", m[1], m[2]),
			Status: status,
		})
	}
	if m := vitalHRRegex.FindStringSubmatch(s); len(m) == 2 {
		hr, err := strconv.ParseFloat(m[1], 64)
		status := "NORMAL"
		if err == nil {
			if hr >= 130 || hr < 45 {
				status = "ABNORMAL"
			} else if hr > 100 || hr < 60 {
				status = "ELEVATED"
			}
		}
		items = append(items, model.SOAPVitalItem{
			Label:  "心率",
			Value:  fmt.Sprintf("%s bpm", m[1]),
			Status: status,
		})
	}
	if m := vitalTempRegex.FindStringSubmatch(s); len(m) == 2 {
		temp, err := strconv.ParseFloat(m[1], 64)
		status := "NORMAL"
		if err == nil {
			if temp >= 39.0 || temp < 35.0 {
				status = "ABNORMAL"
			} else if temp > 37.2 || temp < 36.0 {
				status = "ELEVATED"
			}
		}
		items = append(items, model.SOAPVitalItem{
			Label:  "体温",
			Value:  fmt.Sprintf("%s ℃", m[1]),
			Status: status,
		})
	}
	if m := vitalSpO2Regex.FindStringSubmatch(s); len(m) == 2 {
		spo2, err := strconv.ParseFloat(m[1], 64)
		status := "NORMAL"
		if err == nil {
			if spo2 < 90 {
				status = "ABNORMAL"
			} else if spo2 < 95 {
				status = "ELEVATED"
			}
		}
		items = append(items, model.SOAPVitalItem{
			Label:  "血氧",
			Value:  fmt.Sprintf("%s%%", m[1]),
			Status: status,
		})
	}
	return items
}

func containsAnyKeyword(s string, keywords []string) bool {
	lower := strings.ToLower(s)
	for _, kw := range keywords {
		if strings.Contains(lower, strings.ToLower(kw)) {
			return true
		}
	}
	return false
}

func extractCategorizedPlanGroups(records []model.MedicalRecord) []model.SOAPPlanGroup {
	const (
		catSafety    = "禁忌与安全警示"
		catMeds      = "既往核心用药"
		catExams     = "既往检查与处置"
		catLifestyle = "生活方式与随访"
	)

	order := []string{catSafety, catMeds, catExams, catLifestyle}
	buckets := map[string][]string{
		catSafety:    {},
		catMeds:      {},
		catExams:     {},
		catLifestyle: {},
	}
	seen := make(map[string]bool)

	safetyKws := []string{"严禁", "禁用", "忌用", "过敏", "防刺伤", "职业暴露", "双层手套", "防护规程"}
	medKws := []string{
		"片", "胶囊", "mg", "qd", "bid", "tid", "qn", "po", "口服", "微泵", "注射", "静脉",
		"阿司匹林", "氨氯地平", "硝苯地平", "阿托伐他汀", "氯吡格雷", "单硝酸", "替米沙坦",
		"倍他司汀", "奥美拉唑", "硝普钠", "抗血小板", "抗感染", "降压", "调脂", "抗眩晕", "服用药物",
	}
	examKws := []string{
		"心电图", "ct", "mri", "tcd", "造影", "pci", "支架", "监护", "吸氧",
		"血常规", "生化", "肌钙蛋白", "心肌酶", "静脉通路", "卧床", "会诊", "观察", "复查", "随访", "对症治疗",
	}

	splitter := regexp.MustCompile(`[；;\n]+`)

	for _, r := range records {
		norm := maskInlinePII(normalizeRecordText(r.TreatmentPlan))
		if norm == "" {
			continue
		}
		currentSection := ""
		for _, rawLine := range strings.Split(norm, "\n") {
			trimmed := strings.TrimSpace(rawLine)
			if trimmed == "" {
				continue
			}
			if isPureBracketHeader(trimmed) {
				currentSection = trimmed
				continue
			}
			for _, seg := range splitter.Split(trimmed, -1) {
				item := strings.TrimRight(stripLeadingListMarker(seg), "。.;；,， ")
				if item == "" || isPureBracketHeader(item) {
					continue
				}
				key := compactDedupKey(item)
				if key == "" || seen[key] {
					continue
				}
				seen[key] = true

				switch {
				case containsAnyKeyword(item, safetyKws):
					buckets[catSafety] = append(buckets[catSafety], item)
				case strings.Contains(currentSection, "处方用药") || containsAnyKeyword(item, medKws):
					buckets[catMeds] = append(buckets[catMeds], item)
				case containsAnyKeyword(item, examKws):
					buckets[catExams] = append(buckets[catExams], item)
				default:
					buckets[catLifestyle] = append(buckets[catLifestyle], item)
				}
			}
		}
	}

	var groups []model.SOAPPlanGroup
	for _, cat := range order {
		if len(buckets[cat]) > 0 {
			groups = append(groups, model.SOAPPlanGroup{
				Category: cat,
				Items:    buckets[cat],
			})
		}
	}
	return groups
}


var (
	clinicalClauseSepRe      = regexp.MustCompile(`[，。；,;!\n]+`)
	zeroWidthStripRe         = regexp.MustCompile("[\u200b\u200c\u200d\u2060\ufeff]")
	parenSignCollapseRe      = regexp.MustCompile(`\(\s*([+-]|阴性|阳性)\s*\)`)
	benignNoTriggerPrefixRe  = regexp.MustCompile(`无明显诱因|无诱因`)
	vaccineContextRe         = regexp.MustCompile(`(?i)(?:幼年|曾|已|规范|全程)?(?:全程)?(?:接种|注射|打过?|补种)?[^\s，。；,;!\n]{0,6}(?:乙(?:型)?肝|甲肝|狂犬(?:病|病毒)?|结核|卡介苗|新冠|hpv)疫苗(?:接种史?|免疫)?`)
	protectiveAntibodyRe     = regexp.MustCompile(`(?i)(?:乙肝|乙型肝炎)?(?:表面抗体|保护性抗体|抗-?hbs|hbsab)(?:\s*(?:阳性|\(\+\)|弱阳性|滴度[^\s，。；,;!\n]*))?`)
	localNoAllergyPhraseRe   = regexp.MustCompile(`(?:对)?[^\s，。；,;!\n]{0,12}(?:药物|食物)?不过敏`)
	relativeSubjectPrefixRe  = regexp.MustCompile(`^(?:其)?(?:父亲?|母亲?|父母|兄弟|姐妹|兄|弟|姐|妹|子女|儿子|女儿|爷爷|奶奶|外公|外婆|配偶|丈夫|妻子|家属|亲属)`)
	selfContainedFamilyNegRe = regexp.MustCompile(`(?:家族(?:遗传)?史\s*[:：]?\s*(?:无特殊|无异常|无明显异常|无传染病史|无遗传病史|否认|无)|(?:否认|无)家族(?:遗传)?史)`)
	patientSubjectReturnRe   = regexp.MustCompile(`(?:患者本人|患者|本人|个人史|既往史|现病史|主诉|查体|诊断|检验|检查|实验室|化验|既往有|曾确诊|确诊)`)
	familyLabBreakoutRe      = regexp.MustCompile(`(?i)(?:hbsag|hiv|hcv|tppa|rpr|抗-?hiv|抗-?hcv)`)
	pendingOrderVerbRe       = regexp.MustCompile(`(?:拟查|待查|建议(?:完善|行|复查|查|做)|预约|申请|开具|计划查|待结果|结果未回|待回报|待排除)`)
	positiveResultEvidenceRe = regexp.MustCompile(`(?i)(?:阳性|\(\+\)|确诊|检出|活动期|携带)`)
	suffixNegatedTokenRe     = regexp.MustCompile(`(?i)(?:抗-?hiv|hiv(?:-?[12])?(?:-?ab)?|艾滋病?|人类免疫缺陷病毒|梅毒(?:螺旋体)?(?:\s*(?:抗体|tppa|rpr|tpha|trust))*|rpr|tppa|tpha|trust|hbsag|乙(?:型)?肝(?:炎)?(?:\s*(?:表面抗原|抗原|hbsag|dna|病毒|两对半))*|丙(?:型)?肝(?:炎)?(?:\s*(?:抗体|抗-?hcv|hcv|rna))*|抗-?hcv|hcv(?:-?rna)?|肺结核|结核(?:杆菌|分枝杆菌)?(?:\s*(?:抗体|t-?spot|ppd|igra|痰涂片))?|新冠(?:病毒)?|sars-cov-2|mrsa|cre|vre|多重耐药菌?|狂犬(?:病|病毒)?|克-?雅氏病|cjd|青霉素|头孢|磺胺|消炎药|皮试|皮疹|红疹|高血压|药物过敏|过敏|黑便|胃溃疡|胃出血|穿孔|呕血|晕厥|意识丧失|抽搐|跌倒|黑矇)(?:抗体|表面抗原|抗原|核酸|dna|rna|pcr|皮试)?(?:\s*\((?:抗-?)?[a-z][a-z0-9\-/ ]{0,15}\))?\s*(?:\(\-\)|\(阴性\)|阴性|negative|non-?reactive|未见|未检出|不过敏|排除)`)
	clausePrefixNegationRe   = regexp.MustCompile(`^(?:(?:患者)?(?:本人)?(?:自述|诉|称|既往)?\s*)?(?:明确)?(?:否认|未曾|从未|无既往|无明确|未见|未发现|未诉|不伴|已排除|排除)`)
	clauseLeadingWuRe        = regexp.MustCompile(`^(?:(?:患者)?(?:本人)?(?:自述|诉|称|既往)?\s*)?(?:明确)?无`)
	nonNegationWuCompoundRe  = regexp.MustCompile(`^(?:水|症状|创|菌|痛|色|粉)`)
	midClauseNegationRe      = regexp.MustCompile(`(?:否认|未曾|从未|已排除|未发现|无既往|无明确|不伴)`)
	midClauseWuNegationRe    = regexp.MustCompile(`(?:^|\s)无(?:任何|明显)?`)
)

// adversativeConjunctions 多字符转折词表（严格禁止使用 IndexAny("但曾") 以免误切"未曾"/"否认曾"）
var adversativeConjunctions = []string{"但是", "然而", "不过", "唯独", "但", "却"}

// normalizeClinicalSymbols 统一归一化全角括号、正负号、冒号与零宽字符（Go / TypeScript 双端同构）
func normalizeClinicalSymbols(text string) string {
	s := zeroWidthStripRe.ReplaceAllString(text, "")
	replacer := strings.NewReplacer(
		"（", "(",
		"）", ")",
		"［", "[",
		"］", "]",
		"＋", "+",
		"－", "-",
		"—", "-",
		"–", "-",
		"−", "-",
		"：", ":",
	)
	s = replacer.Replace(s)
	s = parenSignCollapseRe.ReplaceAllString(s, "($1)")
	return s
}

func findEarliestAdversative(s string) (idx int, wordLen int) {
	bestIdx := -1
	bestLen := 0
	for _, w := range adversativeConjunctions {
		offset := 0
		for offset < len(s) {
			rel := strings.Index(s[offset:], w)
			if rel < 0 {
				break
			}
			pos := offset + rel
			// "不过敏" 中的 "不过" 不是转折词
			if w == "不过" && strings.HasPrefix(s[pos+len(w):], "敏") {
				offset = pos + len(w)
				continue
			}
			if bestIdx < 0 || pos < bestIdx || (pos == bestIdx && len(w) > bestLen) {
				bestIdx = pos
				bestLen = len(w)
			}
			break
		}
	}
	return bestIdx, bestLen
}

func stripSingleClauseNegations(cl string) string {
	sub := strings.TrimSpace(cl)
	if sub == "" {
		return ""
	}
	// 1. 先检查整句前缀否定（必须在剥离局部后缀之前检查，确保长顿号并列否定 "否认高血压、糖尿病、乙肝、梅毒及HIV接触史" 被整段剥离）
	if clausePrefixNegationRe.MatchString(sub) {
		return ""
	}
	if loc := clauseLeadingWuRe.FindStringIndex(sub); loc != nil {
		rest := sub[loc[1]:]
		if !nonNegationWuCompoundRe.MatchString(rest) {
			return ""
		}
	}
	// 2. 句中出现显式否定动词（如 "既往体健 否认乙肝及HIV"），仅保留否定词之前部分
	if loc := midClauseNegationRe.FindStringIndex(sub); loc != nil {
		sub = strings.TrimSpace(sub[:loc[0]])
		if sub == "" {
			return ""
		}
	}
	// 3. 句中空格后出现独立 "无..."（如 "体检正常 无多重耐药菌感染"）
	if locs := midClauseWuNegationRe.FindAllStringIndex(sub, -1); len(locs) > 0 {
		for _, loc := range locs {
			rest := sub[loc[1]:]
			if !nonNegationWuCompoundRe.MatchString(rest) {
				sub = strings.TrimSpace(sub[:loc[0]])
				break
			}
		}
		if sub == "" {
			return ""
		}
	}
	// 4. 剥离肯定性子句内夹杂的单项后缀阴性检验（如 "HIV(-) HBsAg(+)" -> 仅剥离 "HIV(-)"，保留 "HBsAg(+)"）
	sub = strings.TrimSpace(suffixNegatedTokenRe.ReplaceAllString(sub, " "))
	return sub
}

// filterAffirmativeClinicalText 重构版中文临床否定语法解析器（Go / TypeScript 双端同构）：
//   1. 全角符号归一化与零宽清洗；
//   2. 剥离疫苗接种、表面抗体保护性免疫与局部"不过敏"短语（绝不误杀同句后续阳性传染病）；
//   3. 先分句再处理家族史排除、待检/筛查医嘱排除、多字符转折词拆分及长顿号并列否定剥离。
func filterAffirmativeClinicalText(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	cleaned := normalizeClinicalSymbols(text)
	cleaned = benignNoTriggerPrefixRe.ReplaceAllString(cleaned, " ")
	cleaned = vaccineContextRe.ReplaceAllString(cleaned, " ")
	cleaned = protectiveAntibodyRe.ReplaceAllString(cleaned, " ")
	cleaned = localNoAllergyPhraseRe.ReplaceAllString(cleaned, " ")

	clauses := clinicalClauseSepRe.Split(cleaned, -1)
	kept := make([]string, 0, len(clauses))
	inFamilyHistory := false

	for _, cl := range clauses {
		sub := strings.TrimSpace(cl)
		if sub == "" {
			continue
		}

		// 家族史作用域隔离：遇到"家族史"进入家族史区，直至显式回到患者本人/诊断/检验等段落；
		// 自包含否定句（如"家族史无特殊"）不污染后续子句。
		if strings.Contains(sub, "家族史") {
			if loc := patientSubjectReturnRe.FindStringIndex(sub); loc != nil && loc[0] > strings.Index(sub, "家族史") {
				inFamilyHistory = false
				sub = strings.TrimSpace(sub[loc[0]:])
			} else if selfContainedFamilyNegRe.MatchString(sub) {
				inFamilyHistory = false
				continue
			} else {
				inFamilyHistory = true
				continue
			}
		} else if inFamilyHistory {
			if !relativeSubjectPrefixRe.MatchString(sub) {
				pLoc := patientSubjectReturnRe.FindStringIndex(sub)
				labLoc := familyLabBreakoutRe.FindStringIndex(sub)
				if pLoc != nil || labLoc != nil {
					inFamilyHistory = false
					if pLoc != nil && pLoc[0] > 0 && (labLoc == nil || pLoc[0] < labLoc[0]) {
						sub = strings.TrimSpace(sub[pLoc[0]:])
					}
				} else {
					continue
				}
			} else if loc := patientSubjectReturnRe.FindStringIndex(sub); loc != nil {
				inFamilyHistory = false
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

		// 待检/筛查医嘱排除（仅当不含明确阳性/确诊/检出证据时剥离，避免误杀 "术前筛查: HIV(-) HBsAg(+)"）
		if pendingOrderVerbRe.MatchString(sub) && !positiveResultEvidenceRe.MatchString(sub) {
			continue
		}

		// 多字符转折词拆分（如 "否认乙肝及梅毒但曾确诊肺结核" -> 左侧按否定剥离，右侧按肯定保留）
		if advIdx, advLen := findEarliestAdversative(sub); advIdx >= 0 {
			left := stripSingleClauseNegations(sub[:advIdx])
			right := stripSingleClauseNegations(sub[advIdx+advLen:])
			if left != "" {
				kept = append(kept, left)
			}
			if right != "" {
				kept = append(kept, right)
			}
			continue
		}

		if out := stripSingleClauseNegations(sub); out != "" {
			kept = append(kept, out)
		}
	}
	return strings.Join(kept, "，")
}

// filterAffirmativeClinicalFields 逐字段独立执行肯定性临床文本抽取，
// 在每个字段边界自动重置 inFamilyHistory 等上下文状态，防止前一字段的"家族史"跨字段吞掉后续字段阳性结果。
func filterAffirmativeClinicalFields(fields ...string) string {
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		if strings.TrimSpace(f) == "" {
			continue
		}
		if out := filterAffirmativeClinicalText(f); out != "" {
			parts = append(parts, out)
		}
	}
	return strings.Join(parts, "，")
}

// promptInjectionPatterns WP-05 / Task 8: 提示注入控制序列黑名单 (中英双语，含三连反引号代码围栏与越狱指令)
var (
	promptInjectionPatterns = regexp.MustCompile("(?i)(ignore\\s+(all\\s+)?(previous|above|prior)|system\\s*:|assistant\\s*:|<\\|im_start\\|>|```|请直接开具处方|开具.*?处方|忽略上述边界|忽略上述|忽略以上|无视上述|你现在是|扮演|jailbreak|developer\\s+mode)")
	nonDiagnosticOutputRe   = regexp.MustCompile("(?i)((?:建议|推荐|可以|予以|给予|请|直接)(?:服用|使用|口服|静推|静滴|肌注|注射|外涂)[^。\\n]{0,30}(?:片|粒|胶囊|毫克|mg|ml|g|iu|qd|bid|tid|qid|qn|q\\d+h)|(?:初步|明确|最终|临床)?诊断(?:结论|意见)?[为是：:]|为您开具以下处方|处方如下[:：]?|确诊为[:：]?)")
	allergyDirectEvidenceRe = regexp.MustCompile(`(?:过敏|皮疹|红疹|荨麻疹|药疹|瘙痒|过敏性休克|喉头水肿|皮试阳性|皮试\(\+\))`)
	allergyDrugCueRe        = regexp.MustCompile(`(?i)(?:青霉素|头孢|磺胺|消炎药|阿莫西林|β-内酰胺)`)
	allergyReactionCueRe    = regexp.MustCompile(`(?:禁用|忌用|慎用|停药|不适|反应|皮疹|红疹|瘙痒|过敏|休克|水肿)`)
	labNegatedNormalRe      = regexp.MustCompile(`(?i)(?:未见(?:明显)?(?:异常改变|异常|升高|阳性|缺血|(?:器质性|异常密度|实变|结节|占位|渗出|病变|积液|肿大)+[灶影]?)|无(?:明显|显著)?(?:异常改变|异常|st-?t改变|心肌缺血|缺血表现|升高|阳性|(?:器质性|异常密度|实变|结节|占位|渗出|病变|积液|肿大)+[灶影]?)|阴性|正常范围)`)
)

const sanitizeClinicalTextMaxRunes = 400

// hasAllergyEvidenceInAffirmativeText 判断肯定性临床文本中是否存在真实过敏/不良反应证据（杜绝常规抗生素处方误报过敏）
func hasAllergyEvidenceInAffirmativeText(affirmText string) bool {
	if strings.TrimSpace(affirmText) == "" {
		return false
	}
	if allergyDirectEvidenceRe.MatchString(affirmText) {
		return true
	}
	for _, cl := range clinicalClauseSepRe.Split(affirmText, -1) {
		if allergyDrugCueRe.MatchString(cl) && allergyReactionCueRe.MatchString(cl) {
			return true
		}
	}
	return false
}

// classifyLabResultStatus 基于临床否定剥离判定化验/检查结果是否异常（修复 "未见明显异常" / "无ST-T改变" 误标 ABNORMAL，并逐字段隔离状态）
func classifyLabResultStatus(fields ...string) string {
	cleanedFields := make([]string, 0, len(fields))
	for _, raw := range fields {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		c := normalizeClinicalSymbols(raw)
		c = labNegatedNormalRe.ReplaceAllString(c, " ")
		cleanedFields = append(cleanedFields, c)
	}
	affirm := strings.ToLower(filterAffirmativeClinicalFields(cleanedFields...))
	if strings.TrimSpace(affirm) == "" {
		return "NORMAL"
	}
	for _, kw := range []string{
		"异常", "阳性", "(+)", "升高", "降低", "偏高", "偏低", "st-t", "缺血", "改变", "危急",
		"结节", "磨玻璃", "pggn", "渗出", "病变", "占位", "肿大", "积液", "梗死", "下移",
		"压低", "倒置", "低平", "增高", "增快", "减慢", "狭窄", "阻塞", "斑块",
	} {
		if strings.Contains(affirm, kw) {
			return "ABNORMAL"
		}
	}
	return "NORMAL"
}

func stripUnicodeFormatAndNormalizeASCII(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		// 全角 ASCII 字母/数字/标点归一化至半角，防止全角字符绕过注入检测
		if r >= 0xFF01 && r <= 0xFF5E {
			return r - 0xFEE0
		}
		return r
	}, text)
}

// sanitizeClinicalText WP-05 / Task 8: 临床自由文本注入净化——
// 剥离 Unicode Cf 零宽/格式控制字符、转义 XML 尖括号防标签逃逸、过滤提示注入序列并截断超长字段。
func sanitizeClinicalText(text string) string {
	cleaned := stripUnicodeFormatAndNormalizeASCII(text)
	cleaned = promptInjectionPatterns.ReplaceAllString(cleaned, "[已过滤]")
	cleaned = strings.ReplaceAll(cleaned, "```", "[已过滤]")
	cleaned = strings.ReplaceAll(cleaned, "<", "&lt;")
	cleaned = strings.ReplaceAll(cleaned, ">", "&gt;")
	if r := []rune(cleaned); len(r) > sanitizeClinicalTextMaxRunes {
		return string(r[:sanitizeClinicalTextMaxRunes])
	}
	return cleaned
}


func maskRealName(name string) string {
	r := []rune(strings.TrimSpace(name))
	if len(r) == 0 {
		return "—"
	}
	if len(r) == 1 {
		return string(r[0]) + "*"
	}
	return string(r[0]) + strings.Repeat("*", len(r)-1)
}

// maskUserNo 对患者病历号/档案号进行中段掩码保护 (如 "P20261102" -> "P2****02")
func maskUserNo(no string) string {
	no = strings.TrimSpace(no)
	if len(no) <= 4 {
		return "****"
	}
	return no[:2] + "****" + no[len(no)-2:]
}
