package service

import (
	"errors"
	"fmt"
)

// WP-14: service 层共享业务错误定义。
// 控制器依据错误类型映射 HTTP 状态码，service 层不感知 Gin。

var (
	// MaxAuthDays 授权有效期的统一上限（天）。所有授权建立路径（患者授权、密钥解锁、
	// 知情同意、访问策略）均不得签发超过该窗口的授权，防止客户端传 days=100000 这类
	// 无界值实现"一次授权、永久有效"。取 365 天：拒绝无界滥用，同时保留一年期授权能力。
	MaxAuthDays = 365
	// MaxKeyUnlockDays 现场患者密钥解锁授权有效期上限（天），防止临时现场解锁演化为长周期通行证
	MaxKeyUnlockDays = 30

	// ErrRecordNotFound 病历记录不存在
	ErrRecordNotFound = errors.New("病历记录不存在")
	// ErrPatientNotFound 患者档案不存在
	ErrPatientNotFound = errors.New("患者不存在")
	// ErrMissingTarget 未指定目标病历/患者
	ErrMissingTarget = errors.New("请指定病历ID或目标患者ID")
	// ErrEmptyRecordList 申请病历列表为空
	ErrEmptyRecordList = errors.New("请至少勾选一份病历申请权限")
	// ErrRecordListMismatch 申请病历列表存在无效记录
	ErrRecordListMismatch = errors.New("申请病历列表中存在不存在的病历记录")
	// ErrRequestAlreadyHandled 申请单已被处理
	ErrRequestAlreadyHandled = errors.New("该申请已处理过")
	// ErrRequestExpired 申请单已过期
	ErrRequestExpired = errors.New("该调阅申请已过期，无法核准，请由医生重新发起申请")
	// ErrKeyVerifyFailed 患者授权密钥核验失败
	ErrKeyVerifyFailed = errors.New("患者授权密钥核验失败，密钥不正确！请由患者在个人中心核实或重新设置调阅密钥")
	// ErrKeyUnlockLocked 密钥解锁防暴锁定中（参数为剩余分钟数）
	ErrKeyUnlockLocked = errors.New("针对该患者的调阅密钥连续核验失败已达上限，安全防暴锁定中")
	// ErrKeyUnlockLimit 达到连续失败上限触发防暴锁定
	ErrKeyUnlockLimit = errors.New("连续密钥错误已达 5 次，已触发防暴安全保护，锁定当前医生对该患者的密钥解锁通道 15 分钟")
	// ErrKeyUnlockDaysExceeded 密钥解锁授权天数超过 30 天上限
	ErrKeyUnlockDaysExceeded = fmt.Errorf("现场密钥解锁授权有效天数超过上限（最多 %d 天），请缩短授权窗口", MaxKeyUnlockDays)
	// ErrKeyUnlockHighRisk 医生当前处于 HIGH 风险等级，禁止密钥解锁
	ErrKeyUnlockHighRisk = errors.New("零信任风控拦截：当前医生风险等级为高风险 (HIGH)，禁止通过密钥解锁建立授权")
	// ErrBreakGlassBlockedByObjection 24 小时内已被患者异议或监管裁定违规，严禁同医生重复破窗
	ErrBreakGlassBlockedByObjection = errors.New("权限拦截：24 小时内您对该患者/病历的紧急破窗已被患者异议或监管裁定违规，禁止重复发起破窗调阅")
	// ErrBreakGlassCooldown 1 小时内已有有效破窗放行记录，禁止重复刷单破窗
	ErrBreakGlassCooldown = errors.New("该病历在 1 小时内已处于有效急救破窗授权状态：请勿重复发起破窗，直接通过常规调阅接口 GET /api/v1/medical-records/:id 使用既有紧急授权读取病历")
	// ErrUnsupportedPolicyType 不支持的访问策略类型
	ErrUnsupportedPolicyType = errors.New("不支持的策略类型")
	// ErrHospitalNotFound 指定的医疗机构不存在
	ErrHospitalNotFound = errors.New("指定的医疗机构不存在")
	// ErrDoctorNotFound 指定的医生不存在或非执业医生
	ErrDoctorNotFound = errors.New("指定的医生不存在或非执业医生")
	// ErrAuthDaysExceeded 授权有效期超过统一上限
	ErrAuthDaysExceeded = fmt.Errorf("授权有效天数超过上限（最多 %d 天），请缩短授权窗口", MaxAuthDays)
	// ErrTargetHospitalDisabled 目标医疗机构已停用
	ErrTargetHospitalDisabled = errors.New("目标医疗机构已停用，暂不支持新增授权")
	// ErrTargetDoctorIneligible 目标医生不符合新增授权条件
	ErrTargetDoctorIneligible = errors.New("目标医生当前处于受限/停用状态、所属医疗机构已停用或非临床执业医生，暂不支持新增授权")
	// ErrRequestDoctorIneligible 申请医生不符合核准授权条件
	ErrRequestDoctorIneligible = errors.New("申请医生当前账号已受限/停用、所属机构已停用或无临床执业资格，无法核准该调阅申请")
	// ErrEncounterForbidden 终诊归档越权拦截（非开立该次初诊的经治医生本人）
	ErrEncounterForbidden = errors.New("越权拦截：仅开立该次初诊的经治医生本人可签署终审确诊归档")
	// ErrEncounterDoctorDisabled 执业医生账号或所属医疗机构停用/受限
	ErrEncounterDoctorDisabled = errors.New("权限拦截：当前执业账号或所属医疗机构处于停用或受限状态，禁止签署病历")
	// ErrEncounterAlreadyCompleted 就诊病历已完成终审归档并锚定上链
	ErrEncounterAlreadyCompleted = errors.New("状态冲突：该就诊病历已完成终审归档并锚定上链，严禁重复覆写")
	// ErrEncounterPendingExams 尚有未完成的医技检查申请单，禁止提前终诊归档
	ErrEncounterPendingExams = errors.New("尚有未完成的医技检查申请单，请等待检验/影像中心回传结果后再下达最终确诊")
	// ErrEncounterEmptyExamItems 已选择开立医技检查但未提供有效检查项目
	ErrEncounterEmptyExamItems = errors.New("已选择开立医技辅助检查，请至少指定 1 项有效的检查项目")
	// ErrEncounterContradictoryParams need_exam 与 direct_complete 互斥冲突
	ErrEncounterContradictoryParams = errors.New("参数冲突：开具医技检查 (need_exam=true) 与直接终诊归档 (direct_complete=true) 不可同时启用")
	// ErrExamOrderClaimedByOther 检查单已被其他医技人员接单处理中
	ErrExamOrderClaimedByOther = errors.New("该检查申请单已由其他医技人员接单处理中，禁止越权覆盖或抢单回传")
	// ErrMedicalKeyNotSet 患者尚未设置专属调阅密钥
	ErrMedicalKeyNotSet = errors.New("该患者尚未在个人中心设置专属病历调阅密钥，无法通过密钥解锁，请改用在线知情同意申请或紧急破窗通道")
	// ErrExamOrderAlreadyClaimed 检查单已被接单处理或已完成
	ErrExamOrderAlreadyClaimed = errors.New("该检查申请单已被其他医技人员接单处理或已完成，请刷新列表核查")
	// ErrInvalidRestrictionTarget 解除医生限制操作目标非法（非 RESTRICTED 执业医生）
	ErrInvalidRestrictionTarget = errors.New("权限拦截：仅允许解除处于受限 (RESTRICTED) 状态的执业医生限制，禁止解封停用 (DISABLED) 或非医生账号")
	// ErrAIDiagnosticForbidden 0 授权且无本院在途接诊，或账号受限/高危拦截 AI 跨院辅助诊断
	ErrAIDiagnosticForbidden = errors.New("零信任权限拦截：您尚未取得该患者的有效病历授权且无本院在途接诊记录，禁止调用 AI 跨院辅助诊断")
	// ErrAIDiagnosticAllTampered 已授权病历全部处于链上篡改异常态，禁止基于篡改内容生成误导性 AI 临床摘要
	ErrAIDiagnosticAllTampered = errors.New("安全拦截：当前已授权病历全部存在区块链防篡改核验异常，已阻止生成 AI 辅助诊断摘要，请先执行防篡改核验与链上恢复")
)

// ClampAuthDays 将请求的授权天数规范化到 [1, MaxAuthDays]。
// 返回 days<=0 时使用的默认值同时受上限约束，避免默认值本身突破上限。
func ClampAuthDays(days int, fallback int) (int, error) {
	if days <= 0 {
		days = fallback
	}
	if days > MaxAuthDays {
		return 0, ErrAuthDaysExceeded
	}
	return days, nil
}

// ClampKeyUnlockDays 将现场密钥解锁请求的授权天数规范化到 [1, MaxKeyUnlockDays]（上限 30 天）
func ClampKeyUnlockDays(days int, fallback int) (int, error) {
	if days <= 0 {
		days = fallback
	}
	if days > MaxKeyUnlockDays {
		return 0, ErrKeyUnlockDaysExceeded
	}
	return days, nil
}