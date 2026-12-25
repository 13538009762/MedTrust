package service

import (
	"strings"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/repository"
)

// IsAuthorizationNewerThan 比较两条策略的生效顺序：优先按 CreatedAt，同秒或零值时按自增 ID 严格定序，
// 用于判定后续患者审批/密钥解锁是否覆盖先前的 PRIVATE 锁定，以及后续 PRIVATE 锁定是否覆盖先前的全局授权。
func IsAuthorizationNewerThan(a, priv model.Authorization) bool {
	if !a.CreatedAt.IsZero() && !priv.CreatedAt.IsZero() && !a.CreatedAt.Equal(priv.CreatedAt) {
		return a.CreatedAt.After(priv.CreatedAt)
	}
	return a.ID > priv.ID
}

// isOnSitePatientKeyFullUnlock 判定授权是否为患者现场凭个人医疗密钥签发的全档定向解锁（AUTH-KEY-ALL-*）
func isOnSitePatientKeyFullUnlock(a model.Authorization) bool {
	return a.ScopeType == "ALL" && a.AuthTargetType == "DOCTOR" && strings.HasPrefix(a.AuthNo, "AUTH-KEY-ALL-")
}

// matchesAuthorizationTarget 判断单条授权记录的目标主体是否命中指定医生或其所属医院
func matchesAuthorizationTarget(a model.Authorization, doctorID, hospitalID uint64) bool {
	switch a.AuthTargetType {
	case "ALL_DOCTORS":
		return true
	case "DOCTOR":
		return a.AuthTargetID == doctorID
	case "HOSPITAL":
		return hospitalID > 0 && a.AuthTargetID == hospitalID
	default:
		return false
	}
}

// HasActivePrivateLockInAuthorizations 统一检查授权列表中是否存在覆盖指定 recordID 的活跃 SINGLE PRIVATE 隐私锁
func HasActivePrivateLockInAuthorizations(auths []model.Authorization, recordID uint64, now time.Time) bool {
	for _, a := range auths {
		if a.ScopeType == "SINGLE" && a.RecordID == recordID && a.AuthTargetType == "PRIVATE" && a.IsActiveAt(now) {
			return true
		}
	}
	return false
}

// EvaluateConsentInAuthorizations 统一判定患者活跃授权列表在 now 时刻是否对指定 (doctorID, hospitalID, recordID) 授予有效同意。
// 规则（与 DoctorConsentIndex 严格同构）：
//  1. 统一使用 Authorization.IsActiveAt(now) 过滤有效期内的 ACTIVE 记录；
//  2. SINGLE PRIVATE 隐私锁恒优先于常规 ALL 全局策略（即使后续新设 ALL_DOCTORS / HOSPITAL / DOCTOR 全局策略，亦不得击穿单病历 PRIVATE 锁）；
//  3. 仅当存在比最新 PRIVATE 锁更晚授予的单病历显式同意（SINGLE DOCTOR / HOSPITAL / ALL_DOCTORS）或现场患者密钥定向全档解锁（AUTH-KEY-ALL-*）时，方对受权医生放行；
//  4. SINGLE 范围匹配优先于 ALL 全局范围。
func EvaluateConsentInAuthorizations(auths []model.Authorization, doctorID, hospitalID, recordID uint64, now time.Time) (hasConsent bool, isAllDoctors bool) {
	var active []model.Authorization
	var latestPriv *model.Authorization

	for _, a := range auths {
		if !a.IsActiveAt(now) {
			continue
		}
		active = append(active, a)
		if a.ScopeType == "SINGLE" && a.RecordID == recordID && a.AuthTargetType == "PRIVATE" {
			copyA := a
			if latestPriv == nil || IsAuthorizationNewerThan(copyA, *latestPriv) {
				latestPriv = &copyA
			}
		}
	}

	for _, a := range active {
		if a.ScopeType != "SINGLE" || a.RecordID != recordID || a.AuthTargetType == "PRIVATE" {
			continue
		}
		if latestPriv != nil && !IsAuthorizationNewerThan(a, *latestPriv) {
			continue
		}
		if matchesAuthorizationTarget(a, doctorID, hospitalID) {
			hasConsent = true
			if a.AuthTargetType == "ALL_DOCTORS" {
				isAllDoctors = true
			}
		}
	}
	if hasConsent {
		return true, isAllDoctors
	}

	for _, a := range active {
		if a.ScopeType != "ALL" {
			continue
		}
		if latestPriv != nil {
			if !isOnSitePatientKeyFullUnlock(a) || !IsAuthorizationNewerThan(a, *latestPriv) {
				continue
			}
		}
		if matchesAuthorizationTarget(a, doctorID, hospitalID) {
			hasConsent = true
			if a.AuthTargetType == "ALL_DOCTORS" {
				isAllDoctors = true
			}
		}
	}
	return hasConsent, isAllDoctors
}

// DoctorConsentIndex 针对单次列表查询构建的内存哈希索引，将列表页鉴权复杂度由 O(R×A) 降至 O(R)。
type DoctorConsentIndex struct {
	doctorID       uint64
	hospitalID     uint64
	privByRecord   map[uint64]model.Authorization
	singleByRecord map[uint64][]model.Authorization
	allByPatient   map[uint64][]model.Authorization
}

// NewDoctorConsentIndex 基于当前页患者集合下推加载的 docAuths 与 privAuths 构建 O(1) 查询索引
func NewDoctorConsentIndex(docAuths, privAuths []model.Authorization, doctorID, hospitalID uint64, now time.Time) *DoctorConsentIndex {
	idx := &DoctorConsentIndex{
		doctorID:       doctorID,
		hospitalID:     hospitalID,
		privByRecord:   make(map[uint64]model.Authorization, len(privAuths)),
		singleByRecord: make(map[uint64][]model.Authorization),
		allByPatient:   make(map[uint64][]model.Authorization),
	}
	addPriv := func(pa model.Authorization) {
		if pa.ScopeType == "SINGLE" && pa.RecordID > 0 && pa.AuthTargetType == "PRIVATE" && pa.IsActiveAt(now) {
			if existing, ok := idx.privByRecord[pa.RecordID]; !ok || IsAuthorizationNewerThan(pa, existing) {
				idx.privByRecord[pa.RecordID] = pa
			}
		}
	}
	for _, pa := range privAuths {
		addPriv(pa)
	}
	for _, a := range docAuths {
		if !a.IsActiveAt(now) {
			continue
		}
		if a.AuthTargetType == "PRIVATE" {
			addPriv(a)
			continue
		}
		if !matchesAuthorizationTarget(a, doctorID, hospitalID) {
			continue
		}
		switch a.ScopeType {
		case "SINGLE":
			if a.RecordID > 0 {
				idx.singleByRecord[a.RecordID] = append(idx.singleByRecord[a.RecordID], a)
			}
		case "ALL":
			if a.PatientID > 0 {
				idx.allByPatient[a.PatientID] = append(idx.allByPatient[a.PatientID], a)
			}
		}
	}
	return idx
}

// HasPrivateLock O(1) 判断目标病历是否存在活跃 SINGLE PRIVATE 隐私锁
func (idx *DoctorConsentIndex) HasPrivateLock(recordID uint64) bool {
	if idx == nil {
		return false
	}
	_, ok := idx.privByRecord[recordID]
	return ok
}

// Evaluate O(1) 评估当前医生对指定 (patientID, recordID) 是否具备有效患者同意（与 EvaluateConsentInAuthorizations 语义完全一致）
func (idx *DoctorConsentIndex) Evaluate(patientID, recordID uint64) (hasConsent bool, isAllDoctors bool) {
	if idx == nil {
		return false, false
	}
	priv, hasPriv := idx.privByRecord[recordID]
	for _, a := range idx.singleByRecord[recordID] {
		if a.PatientID != patientID {
			continue
		}
		if hasPriv && !IsAuthorizationNewerThan(a, priv) {
			continue
		}
		hasConsent = true
		if a.AuthTargetType == "ALL_DOCTORS" {
			isAllDoctors = true
		}
	}
	if hasConsent {
		return true, isAllDoctors
	}
	for _, a := range idx.allByPatient[patientID] {
		if hasPriv {
			if !isOnSitePatientKeyFullUnlock(a) || !IsAuthorizationNewerThan(a, priv) {
				continue
			}
		}
		hasConsent = true
		if a.AuthTargetType == "ALL_DOCTORS" {
			isAllDoctors = true
		}
	}
	return hasConsent, isAllDoctors
}

// HasRecentExplicitDoctorConfirm O(1) 检查患者是否在 30 分钟内刚对当前医生完成显式定向授权或密钥解锁
func (idx *DoctorConsentIndex) HasRecentExplicitDoctorConfirm(patientID, recordID uint64, now time.Time) bool {
	if idx == nil {
		return false
	}
	const confirmWindow = 30 * time.Minute
	priv, hasPriv := idx.privByRecord[recordID]
	check := func(a model.Authorization, isAll bool) bool {
		if a.PatientID != patientID || a.AuthTargetType != "DOCTOR" || a.AuthTargetID != idx.doctorID {
			return false
		}
		if hasPriv {
			if isAll {
				if !isOnSitePatientKeyFullUnlock(a) || !IsAuthorizationNewerThan(a, priv) {
					return false
				}
			} else if !IsAuthorizationNewerThan(a, priv) {
				return false
			}
		}
		if a.CreatedAt.IsZero() {
			return false
		}
		age := now.Sub(a.CreatedAt)
		return age >= -1*time.Minute && age <= confirmWindow
	}
	for _, a := range idx.singleByRecord[recordID] {
		if check(a, false) {
			return true
		}
	}
	for _, a := range idx.allByPatient[patientID] {
		if check(a, true) {
			return true
		}
	}
	return false
}

// CountActiveConsentAuthorizations 统计患者在指定时间点对 (医生/医院/全体医生) 且覆盖指定病历的有效授权数（严格遵循 PRIVATE 优先级）
func CountActiveConsentAuthorizations(patientID, doctorID, hospitalID, recordID uint64, now time.Time) int64 {
	auths, err := repository.DefaultAuthPolicyRepository.ListAuthorizations(patientID, "ACTIVE")
	if err != nil {
		return 0
	}
	if ok, _ := EvaluateConsentInAuthorizations(auths, doctorID, hospitalID, recordID, now); ok {
		return 1
	}
	return 0
}
