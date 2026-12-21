# P2 全角色逻辑问题文件级详细实施计划（14 项，3 个小批次）

> **前置状态**：P0（13 项，含 `TECH-04`）与 P1（29 项）已全部完成并全栈绿灯；黄金路由当前 **91 条**（`tests/golden/routes.txt`）。
> **全局执行红线**：
> 1. 保持 3 份预置种子病历（`REC20250501001`~`003`）验真绿灯及演示账号 `123456` 登录可用（已核实 `department_id` 不参与 V1/V2 哈希计算，但 **`department_name` 参与哈希，绝不可改**）；
> 2. 严禁拆解现有前端巨石 `.vue` 视图组件（仅做最小精准补丁）；
> 3. 停用医院仅拦业务写/接单/调阅，不拦登录与 `JWTAuthMiddleware`；
> 4. 每完成一个小批次均跑完 Go (`go test -p 1 -count=1 ./...`) / Chaincode / Python / Frontend 四端门禁并确认后再推进下一批。

---

## P2-Batch 1：审计不可抵赖、防篡改与 `tamper_tool` v2、链码补偿与统计保真（5 项：`SUP-05` ~ `SUP-09`）

### Task 1.1：`SUP-05` 临床 4 阶段与核验/模拟篡改/恢复真实操作人审计
- `backend/service/encounter_service.go`：`CreateEncounterInitialParams` / `CompleteEncounterFinalParams` 新增 `ClientIP string \`json:"-"\``，`CompleteExamOrderParams` 新增 `ClientIP string`，`ProcessExamOrder` 新增 `clientIP ...string`；在 4 个节点事务提交成功后记录 `CREATE_ENCOUNTER`、`PROCESS_EXAM_ORDER`、`COMPLETE_EXAM_ORDER`、`COMPLETE_ENCOUNTER` 成功审计，`COMPLETE_ENCOUNTER_IDOR` 透传 `IPAddress`。
- `backend/controller/medical_controller.go`：4 个入口传入 `c.ClientIP()`。
- `backend/service/verification_service.go`：保留 `Verify` / `SimulateTamper` / `RestoreTamperedRecord` 签名不变（兼容 18+ 单测），新增 `VerifyByActor` / `SimulateTamperByActor` / `RestoreTamperedRecordByActor` 记录真实 `actorUserID`。
- `backend/controller/supervisor_controller.go`：`VerifyRecord` / `SimulateTamper` / `RestoreTamperedRecord` 调用 `*ByActor` 传入 `c.GetUint64("user_id")`。

### Task 1.2：`SUP-06` 审计日志与核验选择器服务端分页/搜索 + 枚举与联动修复
- `backend/repository/audit_repo.go`：抽离 `applyAuditLogFilters`，新增 `ListAuditLogsPaged(opType, riskLevel, keyword, filter, page, pageSize)`。
- `backend/controller/supervisor_controller.go`：`ListAuditLogs` 支持 `keyword`、`page`、`page_size`（未传分页参数时保持返回数组，向后兼容 `PatientAuditLogView.vue`、`OverviewView.vue` 与 AI 工具）。
- `frontend/src/api/supervisor.ts`：扩展 `listAuditLogsApi` 参数与返回联合类型。
- `frontend/src/views/supervisor/AuditLogView.vue`：移除死选项 `GRANT`，补全真实操作类型与 `INTERCEPTED`/`COMPLETED`/`PENDING`/`PENDING_CHAIN_ANCHOR`/`PARTIAL`/`DEIDENTIFIED_PRECAUTION` 映射，接入服务端分页与防抖搜索，对 `target_type === 'RECORD'` 支持跳转 `/supervisor/verify?record_no=...`。
- `frontend/src/views/supervisor/VerifyView.vue`：接入 `remote` 远程搜索病历并支持 `route.query.record_id` / `route.query.record_no` 自动定位核验。

### Task 1.3：`SUP-07` 三态防篡改核验、未归档禁篡改、IPFS 503 区分与 `tamper_tool` v2
- `backend/service/verification_service.go`：`VerificationResult` 新增 `IsTampered`、`TamperReason`、`SyncStatus`；`SimulateTamperByActor` 拒绝 `FabricTxID == "" || Status != "COMPLETED"`（`ErrRecordNotAnchoredForTamper`）；`RestoreTamperedRecordByActor` 复验后再记录真实结果状态。
- `backend/controller/supervisor_controller.go`：`SimulateTamper` 映射 400；`RestoreTamperedRecord` 未复验通过时返回准确警示文案。
- `backend/controller/medical_controller.go`：`retrieveAndDecryptMedicalFile` 区分 `ipfs.ErrIPFSNodeUnavailable` / `"从 IPFS 拉取密文失败"`（返 503 不标 `TAMPERED`）与解密/验签失败（标 `TAMPERED` 返 409）。
- `frontend/src/types/system.ts`、`frontend/src/views/supervisor/VerifyView.vue`、`frontend/src/components/RecordIntegrityDialog.vue`：三态渲染（`verified` / `is_tampered` / pending/degraded）；未归档禁模拟篡改；恢复后按 `res.data.verified` 区分提示；`is_tampered === true` 禁用受阻的 PDF 下载按钮。
- `tamper_tool/server.py`：保留 `compute_hash` (v1) 兼容测试，新增 `compute_hash_v2` 并在 `get_records()` 中对 `rows` 做二次查询 `medical_files` 计算双版本比对；删除危险的 `ORIGINAL_RECORD_1` 回滚兜底，无快照直接返 400。

### Task 1.4：`SUP-08` 网关修复、补偿因果保序、启动锚定收紧、丢弃审计兜底与 `expire_time`
- `backend/pkg/blockchain/fabric_gateway.go`：`GetHistory` 禁止将 `LOG-...` 审计 ID 冒充 `TxID`。
- `backend/pkg/blockchain/gateway.go`：`UpdateEmergencyStatus` 补全 `supervisor_id` 与 `timestamp`。
- `backend/service/consistency_service.go` & `backend/service/chain_compensation.go`：新增 `recoverEntityTxMeta(businessType, businessID)` 按 `business_type` 精确收敛（防 `REVOKE_AUTH` 错写授权 TxID）；补偿扫描按 `business_id` 因果保序。
- `backend/service/medical_verify_service.go`：`EnsureBaselineLedgerAnchored` 种子未上链保持 `PENDING`，非种子跳过 `TAMPERED` 与 `PENDING` 且空附件记录，补齐 `encounter_type` 与 UTC RFC3339 时间戳。
- `backend/service/audit_service.go`：队列满与停机关闭分支均落库 `ConsistencyTask(BusinessType="AUDIT")` 兜底补偿。
- 6 处授权上链载荷补齐 `"expire_time"`：`authorization_controller.go`、`access_request_service.go`、`access_policy_service.go`（2 处）、`key_unlock_service.go`、`notification_controller.go`。

### Task 1.5：`SUP-09` 急救裁决约束、角色脱敏与监控大屏统计保真
- `backend/service/emergency_service.go`：`AuditEvent` 禁止 `CLOSED_APPROVED` / `UNDER_INVESTIGATION` 附加 `RESTRICTED`/`DISABLED`；`GenerateAuditComparisonSummary` 对 `CONFIRMED` / `PENDING` 如实表述。
- `backend/controller/supervisor_controller.go`：`ListEmergencyEvents` 对 `patient` 隐藏内部风控与争议提示，且仅 `OBJECTED` 生成争议对比卡；`Overview` 以 `CountAnchoredVerified` 算通过率并融合 DB `blockchain_transactions` 统计；`system_controller.go` `GetBlockchainStatus` 融合 DB 最大区块高度。
- `backend/pkg/blockchain/ledger.go`（及 `blockchain_test.go`）：移除 `MockLedger.GetStats()` 硬编码 `+ 24`。
- `backend/repository/medical_repo.go` & `audit_repo.go`：新增 `CountAnchoredVerified()`、`GetBlockchainTxStats()`，修正 `GetDashboardStats()` `pending_audits`、`GetAuthFunnel()` 排除 `PRIVATE` 与过期行、`GetAccessHeatmap()` 限定临床访问操作、`GetHospitalFlow()` 仅统计跨院已核准申请。
- `frontend/src/views/supervisor/OverviewView.vue`：修正事件流筛选、操作映射、`PENDING`/`PENDING_CHAIN_ANCHOR` 徽章与漏斗文案/上限。

---

## P2-Batch 2：医生/医技操作细节与数据保真打磨（4 项：`DOC-14` ~ `DOC-16` + `TECH-05`）

- **`DOC-14`**：`backend/service/medical_query_service.go`（未授权清空 `ExamItems`/`ExamResult`/`OnsetTime`/`Duration`）；`CrossRecordResultTable.vue`、`CrossExamOverviewCard.vue`、`useCrossRecordFilters.ts`（统一以 `row.has_access` 为第一判据，不再将 `"【未取得患者授权】"` 占位符误判为含检查）。
- **`DOC-15`**：`backend/controller/emergency_access_controller.go`（单条与批量统一 `TrimSpace` + `>= 15` rune）；`backend/service/emergency_service.go`（预筛 `isCritical` 补齐 `EMERGENCY`/`POISONING`/`RESPIRATORY`）；`PatientEmergencySearchView.vue`、`AccessRequestAndKeyUnlockDialog.vue`、`useBreakGlassFlow.ts`（同步 15 字门槛与危重枚举）。
- **`DOC-16`**：
  - `EncounterCreateDialog.vue` 动态加载 `listDepartmentsApi(hospital_id)`（同步更新 `useEncounterWorkflow.ts` 默认值）；
  - `encounter_service.go` 与 `pdf_generator.go`（过滤空白 `exam_items` 防卡死 `WAITING_EXAM`，映射 controller 400；移除硬编码病因覆写；`AttestationData` 接入 `SOAPContent`）；
  - `CrossQueryView.vue`、`PatientEmergencySearchView.vue`、`DoctorRecordsView.vue` 绑定 `@adopt-soap`/`@adopt-treatment`；`useCrossAIDiagnostic.ts` 脱敏 `id_card` 不冒充 `user_no`；
  - `AccessRequestAndKeyUnlockDialog.vue` 移除 90 天选项；`key_unlock_service.go`/`key_unlock_controller.go`/`auth_policy_repo.go` 未设密钥前置返回 `ErrMedicalKeyNotSet`（400，不扣锁定计数）且 `UnlockPatientByKey` 自动核销待审申请；
  - `medical_query_service.go` 修复 `only_cross_accessed` 下 `doctorID`/`hospitalID`/`excludeHospitalID` 与二次降级过滤；
  - `useEncounterWorkflow.ts`（空体征不再拼脏占位串）、`useDoctorRecordList.ts`（不再将未归档记录强转 `COMPLETED`）、`useRecordFileActions.ts` & `useDoctorRecordActions.ts`（移除 409 下载失败后新开裸 JSON 页）、`RecordDetailWorkstation.vue` & `RedHeaderPdfPreviewDialog.vue`（主文件取 `files[last]` 与后端一致）。
- **`TECH-05`**：`LabCenterView.vue`（接入 `processExamOrderApi` 领单、移除 `.webp/.gif`、支持 `.dcm/.dicom` 兼容空/`application/octet-stream` MIME）；`encounter_service.go` `ProcessExamOrder` 收紧 CAS 为 `WHERE id = ? AND status = 'PENDING'` 并映射冲突为 HTTP 409。

---

## P2-Batch 3：通知中心、密钥/资料校验、管理员防误操作与种子/Schema 终极统一（5 项：`PAT-10`、`G-08`、`G-09`、`ADM-06`、`ADM-07`）

- **`PAT-10`**：`PersonalView.vue` 与 `AuthManagerView.vue` 统一密钥 6 位门槛与未设密钥提示；`auth_service.go` `UpdateProfileWithContext`/`UpdateAvatar` 回填 `HasMedicalKey`；`router.go` 为 `PUT /auth/medical-key` 补 `RequireRoles("patient")`（不动 service 层以保护 `auth_service_test.go`）；`useSSE.ts` 与 `MainLayout.vue` 补齐 `key_unlock`/`key_unlock_alert` 与跨组件 `medtrust:notifications-sync` 红点实时同步；`EmergencyNoticeView.vue` 修正 `PENDING_AUDIT` 文案并展示 `audit_comment`；`ApproveRequest` 可选支持自定义授权天数（兼容空 Body）。
- **`G-08`**：`notification_controller.go` 扩展支持 `doctor`/`technician`/`supervisor` 聚合待办、修复 `#0` 与非紧急文案、对齐 `break_glass` 类型；`MainLayout.vue` 按用户持久化已读状态、按业务键去重、修正红点计数使“全部已读”生效。
- **`G-09`**：`user_repo.go` `FindByUsername` 支持 `username = ? OR user_no = ?`（建号同步查重 `user_no`）；`PersonalView.vue` 仅患者强制填身份证并动态展示实名匹配徽章；`password.go` 最小长度改用 `utf8.RuneCountInString`（保持 72 字节 bcrypt 上限）；`auth_service.go` 注册/改资料非空手机号与身份证格式校验（注意不破坏 `RegisterPatient("weak_pwd_user", ...)` 与 `p1_admin_governance_test.go` 伪造身份证测试）。
- **`ADM-06`**：`system_controller.go` 部门 CRUD 补同院重名拦截与 `DeleteDepartment` DB 错误 Fail-Closed；对齐 `database/seed_db.py` `audit_logs.result VARCHAR(32)` 与缺失列；同步修复 `deploy/mysql/init.sql`、`backend/repository/seed.go`、`database/seed_db.py`、`ACCOUNTS.md` 中 4 名跨院错配科室医生（联动调整 `doc_chen` 至 `dept_id=6` 并为 `doc_wang` 补本院临床科）及种子 `medical_records.department_id`（**严禁修改 `REC20250501001~003` 的 `department_name`**）。
- **`ADM-07`**：`system_controller.go` `UpdateUserStatus` 禁止自限/禁止停用最后一名 `NORMAL` 管理员/仅 `doctor` 允许 `RESTRICTED`/处理 DB 错误，`CreateUser` 拒绝非医生 `RESTRICTED`，`ListUsers` 返回 `hospital_no` 与全局 `role_counts`；`UserManagementView.vue` 使用真实 `hospital_no`、`has_medical_key` 条件徽章、抽屉支持 `technician` 与接入服务端分页。
