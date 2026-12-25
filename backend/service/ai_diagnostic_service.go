package service

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"

	"medtrust-backend/config"
	"medtrust-backend/model"
)

type AIDiagnosticService struct{}

// DiagnosticAuditMeta 记录诊断辅助调用方链路上下文，便于全链路追踪与审计留痕
type DiagnosticAuditMeta struct {
	Source    string
	IPAddress string
	UserAgent string
	RequestID string
}

var (
	DefaultAIDiagnosticService *AIDiagnosticService
	aiDiagnosticOnce           sync.Once
)

func GetAIDiagnosticService() *AIDiagnosticService {
	aiDiagnosticOnce.Do(func() {
		DefaultAIDiagnosticService = &AIDiagnosticService{}
	})
	return DefaultAIDiagnosticService
}

// AnalyzePatientDiagnosticCorrelation 核心业务：调阅患者已授权病历，进行跨机构 SOAP 结构化摘要与非结构化隐匿线索提取
func (s *AIDiagnosticService) AnalyzePatientDiagnosticCorrelation(doctorID uint64, req model.DiagnosticAssistRequest) (*model.DiagnosticAssistResult, error) {
	return s.AnalyzePatientDiagnosticCorrelationWithContext(context.Background(), doctorID, req, DiagnosticAuditMeta{})
}

// AnalyzePatientDiagnosticCorrelationWithContext 透传请求上下文与链路追踪元数据的诊断辅助入口
func (s *AIDiagnosticService) AnalyzePatientDiagnosticCorrelationWithContext(ctx context.Context, doctorID uint64, req model.DiagnosticAssistRequest, meta DiagnosticAuditMeta) (*model.DiagnosticAssistResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	patient, doctor, err := s.resolveDiagnosticActors(doctorID, req.PatientID)
	if err != nil {
		return nil, err
	}

	scope, err := s.collectTrustedDiagnosticRecords(doctor, patient, doctorID, req.PatientID, meta)
	if err != nil {
		return nil, err
	}

	examOrders := loadTrustedExamOrders(req.PatientID, scope.trustedSet)
	timelineItems := buildDiagnosticTimeline(scope.authorizedRecords)
	pastMeds := extractPastMedications(scope.authorizedRecords)
	abnormalLabs := extractAbnormalLabItems(examOrders)

	combinedText := buildDiagnosticCombinedText(req, scope.authorizedRecords)
	predictedDiseases, symptomCorrelation, medCorrelation, labSummary, analysisSummary, recommendedTreatment, warnings := s.deriveClinicalDeductions(
		combinedText, req, timelineItems, pastMeds, abnormalLabs, patient, scope.authorizedRecords,
	)

	soapSummary := s.generateSOAPSummary(req, patient, scope.authorizedRecords, abnormalLabs)
	hiddenClues := s.extractHiddenAllergyClues(scope.authorizedRecords, req)
	contradictions := s.detectSemanticContradictions(scope.authorizedRecords, req)
	rawPrompt := s.buildDiagnosticPrompt(patient, scope.authorizedRecords, examOrders, req, timelineItems)

	postVerificationGuard, warnings := applyTamperExclusionGuard(scope.excludedTamperedRecords, warnings)

	result := &model.DiagnosticAssistResult{
		PatientID:               patient.ID,
		PatientName:             patient.RealName,
		PatientGender:           patient.Gender,
		PatientAge:              patient.Age,
		PatientNo:               patient.UserNo,
		AuthorizedRecordCount:   len(scope.authorizedRecords),
		TotalExamOrderCount:     len(examOrders),
		AnalysisSummary:         analysisSummary,
		SOAPSummary:             soapSummary,
		HiddenAllergyClues:      hiddenClues,
		SemanticContradictions:  contradictions,
		PostVerificationGuard:   postVerificationGuard,
		ExcludedTamperedCount:   len(scope.excludedTamperedRecords),
		ExcludedTamperedRecords: scope.excludedTamperedRecords,
		TimelineCorrelation:     timelineItems,
		SymptomCorrelation:      symptomCorrelation,
		MedicationCorrelation:   medCorrelation,
		LabCorrelation: model.LabCorrelationDetail{
			AbnormalIndicators: abnormalLabs,
			Summary:            labSummary,
		},
		PredictedDiseases:    predictedDiseases,
		RecommendedTreatment: recommendedTreatment,
		ClinicalWarnings:     warnings,
		RawPrompt:            rawPrompt,
		EngineMode:           "BUILTIN_KNOWLEDGE_ENGINE",
		ModelName:            "MedTrust-SOAP-Extractor-V2",
	}

	s.enrichWithExternalLLM(ctx, meta.RequestID, rawPrompt, result)
	s.enforceNonDiagnosticOutputGuard(result, scope.authorizedRecords)
	logDiagnosticAssistAudit(doctorID, doctor.HospitalID, patient.UserNo, len(scope.authorizedRecords), meta)

	if config.AppConfig.IsProduction() {
		result.RawPrompt = ""
	}
	return result, nil
}

func buildDiagnosticCombinedText(req model.DiagnosticAssistRequest, authorizedRecords []model.MedicalRecord) string {
	combinedText := strings.ToLower(req.CurrentSymptoms + " " + req.PresentIllness)
	for _, r := range authorizedRecords {
		combinedText += " " + strings.ToLower(r.ChiefComplaint+" "+r.Symptoms+" "+r.Diagnosis+" "+r.Etiology)
	}
	return combinedText
}

func applyTamperExclusionGuard(excludedTamperedRecords, warnings []string) (string, []string) {
	if len(excludedTamperedRecords) == 0 {
		return "PASSED (已通过 Go 授权范围后置核验，0 越权引用)", warnings
	}
	guard := fmt.Sprintf(
		"WARNING_TAMPER_EXCLUDED (已通过 Go 授权范围与防篡改核验，已自动隔离剔除 %d 份链上篡改异常病历: %s)",
		len(excludedTamperedRecords),
		strings.Join(excludedTamperedRecords, "、"),
	)
	alert := fmt.Sprintf(
		"⚠️ 【区块链防篡改隔离告警】检测到 %d 份已授权历史病历存在完整性篡改异常（%s），系统已强制隔离剔除，未将其纳入本次 SOAP 摘要及 AI 推理输入，请先执行单条防篡改核验与链上恢复。",
		len(excludedTamperedRecords),
		strings.Join(excludedTamperedRecords, "、"),
	)
	return guard, append([]string{alert}, warnings...)
}

func (s *AIDiagnosticService) enrichWithExternalLLM(ctx context.Context, requestID, rawPrompt string, result *model.DiagnosticAssistResult) {
	aiCfg := config.AppConfig.AI
	apiKey := strings.TrimSpace(aiCfg.APIKey)
	if envKey := strings.TrimSpace(os.Getenv("AI_API_KEY")); envKey != "" {
		apiKey = envKey
	} else if envKey := strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY")); envKey != "" {
		apiKey = envKey
	}
	apiURL := strings.TrimSpace(aiCfg.APIURL)
	if envURL := strings.TrimSpace(os.Getenv("AI_API_URL")); envURL != "" {
		apiURL = envURL
	}
	modelName := strings.TrimSpace(aiCfg.Model)
	if envModel := strings.TrimSpace(os.Getenv("AI_MODEL")); envModel != "" {
		modelName = envModel
	}
	if modelName == "" {
		modelName = "deepseek-flash"
	}
	thinking := strings.ToLower(strings.TrimSpace(aiCfg.Thinking))
	if envThinking := strings.ToLower(strings.TrimSpace(os.Getenv("AI_THINKING"))); envThinking != "" {
		thinking = envThinking
	}
	if thinking == "" {
		thinking = "enabled"
	}
	reasoningEffort := strings.ToLower(strings.TrimSpace(aiCfg.ReasoningEffort))
	if envEffort := strings.ToLower(strings.TrimSpace(os.Getenv("AI_REASONING_EFFORT"))); envEffort != "" {
		reasoningEffort = envEffort
	}
	if reasoningEffort == "" {
		reasoningEffort = "high"
	}

	if apiKey == "" || apiURL == "" || !aiCfg.Enabled {
		return
	}
	llmRes, err := s.callExternalLLMWithOptions(ctx, requestID, apiURL, apiKey, modelName, rawPrompt, externalLLMOptions{
		Temperature:     aiCfg.Temperature,
		Thinking:        thinking,
		ReasoningEffort: reasoningEffort,
	})
	if err != nil {
		log.Printf("[AI-Diagnostic] external LLM failed (model=%s, url=%s): %v — fallback to built-in engine", modelName, apiURL, err)
		return
	}
	if llmRes != nil {
		mergeExternalLLMResult(result, llmRes, modelName)
	}
}

func logDiagnosticAssistAudit(doctorID, hospitalID uint64, patientUserNo string, recordCount int, meta DiagnosticAuditMeta) {
	auditSource := strings.TrimSpace(meta.Source)
	if auditSource == "" {
		auditSource = "WEB_DOCTOR_WORKSTATION"
	}
	auditReason := fmt.Sprintf("跨机构病历 SOAP 结构化摘要与隐匿线索提取 (调阅 %d 份已授权病历)", recordCount)
	if meta.RequestID != "" {
		auditReason += " [req_id=" + meta.RequestID + "]"
	}
	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        doctorID,
		OperationType: "AI_DIAGNOSTIC_ASSIST",
		TargetType:    "PATIENT",
		TargetID:      patientUserNo,
		HospitalID:    hospitalID,
		Result:        "SUCCESS",
		RiskLevel:     "LOW",
		RiskScore:     5,
		Source:        auditSource,
		Reason:        auditReason,
		IPAddress:     meta.IPAddress,
		UserAgent:     meta.UserAgent,
	})
}
