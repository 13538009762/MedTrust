# MedTrust 2.0 全用户视角逻辑修复 — P1 阶段文件级详细实施计划（29 项问题）

> **前置基准**：P0 阶段（Batch 1/2/3，共 13 项问题含 `TECH-04`）已全部落地并通过全栈门禁（Go 15/15 包全绿、Chaincode 4/4、Python 48/48、前端 `vue-tsc` + 96/96 单测 + `vite build`、`tests/golden/routes.txt` 89 条路由一致、`REC20250501001~003` 验真全绿与五角色演示账号 `123456` 登录全绿）。
>
> **本计划范围**：基于最新 P0 之后代码逐行核验结果，将 **P1 阶段 29 项高危/核心业务闭环问题** 拆分为 **4 个严格门禁小批次**，精确到改动文件、当前行号、函数/接口契约、链码/数据库变更点、黄金路由增量与 TDD 回归测试清单。

---

## 全局执行红线与跨批次约束

1. **红线 1（种子与演示基线）**：`REC20250501001~003` 三阶段动态验真保持 100% 绿灯；演示账号（`doc_li` / `tech_lab_a`[`technician`] / `pat_zhang` / `supervisor` / `admin`）使用 `123456` 登录不受阻断（由 `TestRedLine_SeedDemoAccountsLoginWith123456` 持续守护）。
2. **红线 2（禁止拆分巨石 `.vue` 组件）**：所有既有巨石页面（`DoctorRecordsView.vue`、`PatientEmergencySearchView.vue`、`PatientRecordsView.vue`、`AuthManagerView.vue`、`EmergencyAuditView.vue`、`OverviewView.vue`、`MainLayout.vue`、`PersonalView.vue`、`LoginView.vue`、`UserManagementView.vue`）仅做最小精准补丁，严禁重构拆解；仅 `PAT-09` 新增 `/patient/audits` 独立路由视图 `PatientAuditLogView.vue`。
3. **红线 3（`ADM-04` 停用医院边界）**：医院 `status = 0` **仅拦截临床写操作、检查单操作与病历调阅**，**严禁在登录或 `JWTAuthMiddleware` 中全局拦截该院用户登录**；该院用户仍可正常登录查看个人中心与顶部停用警示横幅。
4. **红线 4（小批次全栈门禁）**：每完成 1 个小批次均按 TDD 先写失败测试 -> 实施修复 -> 跑完 Go（`go vet ./...` + `go test -p 1 -count=1 ./...`）、Chaincode（`go test -count=1 -v ./...`）、Python（`pytest -p no:xonsh -v ai_agent tamper_tool`）与 Frontend（`npx vue-tsc --noEmit` + `npx vitest run` + `npm run build`）门禁，汇报确认后再推进下一批次。
5. **跨批次依赖与路由/Schema 变更总表**：

| 批次 | 问题编号（共 29 项） | DB / 链码变更 | 黄金路由表 (`routes.txt`) | 跨批次前置/耦合说明 |
| :--- | :--- | :--- | :--- | :--- |
| **P1-Batch 1** | `DOC-06` ~ `DOC-13`（8 项） | `emergency_access_events` 新增 `batch_no VARCHAR(64)` 索引列（GORM AutoMigrate + 幂等迁移 SQL） | 保持 **89 条**（`DOC-10` 用 `precheck_only` 参数不增路由） | `batch_no` 为 P1-B2 `PAT-04` 整批投诉与通知合并铺路 |
| **P1-Batch 2** | `PAT-04` ~ `PAT-09`、`SUP-01` ~ `SUP-04`、`TECH-03`（11 项） | **链码升级**：`chaincode/medical_contract.go` + `ledger.go` 支持 `SUP-02` `CLOSED_APPROVED -> UNDER_INVESTIGATION` 异议重开与 `SUP-03` 审计理由上链 | 保持 **89 条**（复权/重试/撤全/审计路由均已挂载） | 落地**决策 2 (`SUP-02`)** 与**决策 3 (`PAT-05`)** |
| **P1-Batch 3** | `G-02` ~ `G-07`（6 项） | 无 Schema/链码变更 | 保持 **89 条**（`/auth/logout` 放行停用用户拉黑） | 批内**先修 `G-07` 再接 `G-04`**，避免演示模式 `getMeApi()` 误触发强改密 |
| **P1-Batch 4** | `ADM-02` ~ `ADM-05`（4 项） | `model.User` 增加计算字段 `hospital_status *int8`（`gorm:"-"`） | **89 → 91 条**（新增 `PUT /system/users/:id` 与 `POST /system/users/:id/unlock`） | 复用 P1-B3 `G-04` 的 `getMeApi()` 同步停用医院横幅 |

---

## P1-Batch 1：医生本地诊疗、跨院联查与急救检索闭环（8 项：`DOC-06` ~ `DOC-13`）

### Task 1.1：`DOC-06` 初诊跳跨院联查优先 `patient_id` 精准检索 + 修正 `only_cross_accessed` 串人

- **修改文件**：
  - `frontend/src/views/doctor/DoctorRecordsView.vue` (`L302-323` `goToCrossQueryForPatient`)
  - `frontend/src/composables/useDoctorRecordList.ts` (`L128-152` 同步清理或对齐 `goToCrossQueryForPatient`)
  - `frontend/src/composables/useCrossRecordQuery.ts` (`L212-227` `initFromRouteQuery`、`L293-402` `searchCrossRecords`、`L420-463` 路由监听与冷启动判定)
  - `frontend/src/views/doctor/CrossQueryView.vue` (`L292-294`) & `frontend/src/views/doctor/components/CrossQueryHeaderBar.vue` (`L18, 46-58, 76`)
  - `backend/service/medical_query_service.go` (`L88-104` `onlyCrossAccessed` 分支补齐 `patientID > 0` 过滤)
- **接口与行为契约**：
  - 初诊页跳 `/doctor/cross-query` 时传 `{ patient_id, patient_name, scope: 'all', from: 'encounter_create' }`（不再把星号脱敏 `id_card` 塞进 `searchKeyword`）。
  - `useCrossRecordQuery` 新增 `routePatientId = ref<number | undefined>()`：当 `route.query.patient_id` 有效时，请求 `listRecordsApi({ patient_id, ... })` 并在顶部患者横幅显示真实 `patient_name`（清空搜索框或点击清除目标患者时同步清除 `routePatientId`）。
  - 后端 `GetRecords` 在 `onlyCrossAccessed == true && patientID > 0` 时同样施加 `query.Where("patient_id = ?", patientID)`，杜绝跨患者混入破窗记录。
- **回归测试**：
  - 前端：`frontend/src/composables/__tests__/useCrossRecordQuery.spec.ts` 新增 `patient_id` 精准查询不发送脱敏 `id_card` 用例；
  - 后端：`backend/controller/batch1_p0_regression_test.go`（或新增 `backend/controller/p1_doctor_clinical_test.go`）断言 `only_cross_accessed=true&patient_id=X` 仅返回患者 X 的记录。

### Task 1.2：`DOC-07` 多患者终诊子标签独立 `finalForm` 状态隔离与提交后自动清理

- **修改文件**：
  - `frontend/src/composables/useEncounterWorkflow.ts` (`L26-31`, `L193-226`, `L379-415`, `L642-700`)
  - `frontend/src/views/doctor/DoctorRecordsView.vue` (`L67-78`, `L207`, `L374-394`, `L460-467`)
- **接口与行为契约**：
  - 在 `useEncounterWorkflow` 中维护 `finalFormDrafts = new Map<number, FinalFormDraft>()`（含 `diagnosis`, `etiology`, `treatment_plan`, `soap_content`, `soapManuallyEdited`, `lastGeneratedFinalSoap`），同时将终诊的 `soapManuallyEdited` 与初诊 `directForm` 解耦，避免互串。
  - `openFinalDialog(rec)` / `switchFinalRecord(rec)` 在切换前自动保存当前 `activeRecordForFinal.id` 的草稿，并按新 `rec.id` 恢复或初始化独立表单。
  - `submitFinalEncounter()` 成功后：删除该 `recordId` 的 `finalFormDrafts` 与 `openedFinalSnapshots`，调用 `callbacks.onFinalSubmitted?.(recordId)` 自动 `workspaceTabs.closeSubTab('dr_final_' + recordId)` 并重置当前 `finalForm` / `activeRecordForFinal`。
- **回归测试**：
  - `frontend/src/composables/__tests__/useEncounterWorkflow.spec.ts` 新增「打开患者 A -> 切到患者 B 编辑 -> 切回患者 A」表单严格隔离与「提交成功后清空草稿并触发关闭回调」单测。

### Task 1.3：`DOC-08` 非图片检查附件接入 `/medical-files/:id/view|download` + 终诊页嵌入附件阅片

- **修改文件**：
  - `frontend/src/views/doctor/components/MedicalRecordUploadDialog.vue` (`L52-61`, `L103-109`)
  - `frontend/src/views/doctor/components/RecordDetailWorkstation.vue` (`L248-257`, `L512-519`)
  - `frontend/src/views/doctor/components/FinalDiagnosisDialog.vue` (`L53-72`, `L192-206`)
  - `frontend/src/composables/useDoctorRecordActions.ts` (`L26-64`) & `frontend/src/composables/useRecordFileActions.ts` (`L20-58`)
  - `frontend/src/views/doctor/DoctorRecordsView.vue` (`L68-77`, `L117-128`) & `frontend/src/views/doctor/CrossQueryView.vue` (`L134-151`)
- **接口与行为契约**：
  - `MedicalRecordUploadDialog.vue` 非图片附件行（PDF/TXT/DICOM）改为 emit `view-file(file)` 与 `download-file(file)`（不再误触发母病历红头 PDF）。
  - `useDoctorRecordActions` 与 `useRecordFileActions` 新增 `openAttachmentFile(file)`（调用 `buildMedicalFileViewUrl(file.id)` 打开带一次性 `?ticket=` 的附件预览页）与 `downloadAttachmentFile(file)`（调用 `buildMedicalFileDownloadUrl(file.id)` 触发原文件名下载）。
  - `FinalDiagnosisDialog.vue` 在检查结果区块下方渲染 `record.files` 附件卡片（支持图片预览弹窗、PDF/非图片附件原件预览与下载），并在 `DoctorRecordsView.vue` 接通事件。
- **回归测试**：
  - `frontend/src/composables/__tests__/batch1P0.spec.ts` 补齐 `openAttachmentFile` / `downloadAttachmentFile` 调用 `/medical-files/:id/(view|download)` 票据链路单测。

### Task 1.4：`DOC-09` 院感扫描逐字段独立过滤（根治“家族史”跨字段吞阳性）+ 授权范围透传

- **修改文件**：
  - `backend/service/ai_diagnostic_service.go` (`L299`, `L702-717`, `L799-811`, `L1077-1145`, `L1177-1185`)：新增 `filterAffirmativeClinicalFields(fields ...string) string`，逐字段调用 `filterAffirmativeClinicalText`（每个字段边界自动重置 `inFamilyHistory = false`）。
  - `backend/service/infection_service.go` (`L506-517`, `L538-605`)：`evaluateRisksWithScope` 对病历 7 字段与检查单 2 字段改用逐字段独立扫描，绝不裸逗号拼接后共享 `inFamilyHistory` 状态。
  - `backend/service/medical_query_service.go` (`L568-597`)：保留 `GetRecordByID(id)` 向后兼容，新增 `GetRecordByIDForCaller(id, callerUserID uint64, callerRole string)`：
    - `patient` 本人传入 `nil`（本人全量病历免脱敏）；
    - `doctor` 计算调用者对该患者已获权（含本人开具/同院合规/有效授权/有效 24h 破窗）的病历集合 `authorizedRecordIDs`（始终含当前 `rec.ID`）传入 `AnalyzePatientRisksWithScope`。
  - `backend/controller/medical_controller.go` (`L209` `GetByID`、`L1188` `GetRecordInfectionRisks` 患者本人改调 `AnalyzePatientRisks(rec.PatientID)`）、`backend/controller/emergency_access_controller.go` (`L300`)、`backend/service/key_unlock_service.go` (`L307`)。
- **回归测试**：
  - `backend/service/infection_service_test.go` 新增 `TestInfectionScan_FamilyHistoryDoesNotSwallowNextFieldPositive`（现病史含“家族史无特殊”，检查结果含 `HBsAg(+)` / `HIV抗体阳性` 必须检出阳性高危）；
  - `backend/controller/p1_doctor_clinical_test.go` 新增 `TestGetRecordByID_OwnAuthoredInfectionRecordNotDeidentified`（医生查看本人为同一患者开具的第 2 份复诊病历时，第 1 份本人开具的乙肝病历不再降级为 `DEIDENTIFIED`；患者查本人病历同样返回完整预警）。

### Task 1.5：`DOC-10` 跨院调阅只读预检 vs 显式建单、活跃待审去重、`PENDING_CONFIRM` 解析与 `ALL` 传参

- **修改文件**：
  - `backend/controller/access_request_controller.go` (`L16-50` `AccessRequestDTO` 新增 `PrecheckOnly bool \`json:"precheck_only"\``)
  - `backend/service/access_request_service.go` (`L23-84`, `L115-198`, `L200-294`)
  - `backend/repository/auth_policy_repo.go` (`L110-145` 新增 `FindActivePendingRequest(doctorID, patientID, recordID uint64, scopeType string, now time.Time)`)
  - `frontend/src/types/access.ts` (`L55-62` 增加 `precheck_only?: boolean`)
  - `frontend/src/composables/useBreakGlassFlow.ts` (`L128-222`, `L272-301`)
- **接口与行为契约**：
  - `POST /api/v1/access/requests`：
    - 当 `precheck_only: true`（或 `decision.Allowed == true`）时，仅执行 `AccessEngine.Evaluate` 返回风险评估决策，**绝不落库 `PENDING` 幽灵申请**；
    - 当显式提交申请（`precheck_only: false`、`ApplyConsent`、`BatchApplyConsent`）时，先查未过期的同维度活跃 `PENDING` 申请，若已存在则幂等复用返回（`deduplicated: true`），不重复建单与刷屏 SSE。
  - 前端 `useBreakGlassFlow.ts`：
    - 打开跨院解锁弹窗评估风险时传 `precheck_only: true`；
    - `catch` 分支解析 403 响应体 `errData.decision`：`PENDING_CONFIRM` / `REQUIRE_AUTHORIZATION` 保留对应状态并默认停留在 `CONSENT`（患者授权/密钥解锁）页签，仅 `NEED_BREAK_GLASS` 或 `REJECTED` 对应展示破窗/拦截态；
    - `submitConsentRequest()` 选中 `scope_type === 'ALL'` 时显式发送 `{ patient_id: target.patient_id, record_id: 0, scope_type: 'ALL', purpose, days }`。
- **回归测试**：
  - `backend/controller/access_batch_consent_test.go` 新增预检不落库、重复申请幂等去重、以及 `scope_type='ALL'` + `patient_id` 不降级为 `SINGLE` 测试；
  - `frontend/src/composables/__tests__/useBreakGlassAndTimeline.spec.ts` 新增 403 `PENDING_CONFIRM` 解析与 `ALL` 传参断言。

### Task 1.6：`DOC-11` 批量破窗跳过已获权记录、0 解锁非 200 返回与 `batch_no` 批次防误报

- **修改文件**：
  - `backend/model/emergency.go` (`L8-41` 新增 `BatchNo string \`gorm:"type:varchar(64);index" json:"batch_no,omitempty"\``)
  - `deploy/mysql/migrations/20261219_add_emergency_batch_no.sql`（幂等检查列存在后 `ALTER TABLE emergency_access_events ADD COLUMN batch_no VARCHAR(64) DEFAULT ''` + 索引）
  - `backend/controller/emergency_access_controller.go` (`L25-197` `EmergencyBatchAccess`)
  - `backend/service/emergency_service.go` (`L30-165` 支持写入 `BatchNo`、`L431-474`)
  - `backend/repository/emergency_repo.go` (`L190-201` `CountRecentBreakGlassBursts`：按 `COALESCE(NULLIF(batch_no,''), event_no)` 去重计次，同批 N 条只记 1 次突发！)
  - `backend/controller/supervisor_controller.go` (`L110-161` `burstCountMap` 同步按 `batch_no` 去重计次)
- **接口与行为契约**：
  - `EmergencyBatchAccess` 循环前生成单次 `batchNo := "BG-BATCH-..."`，对患者每份病历先做只读常规鉴权 `EvaluateAccess(..., false)`：若已 `Allowed == true`（本人/同院合规/已有有效授权/有效 24h 破窗），直接跳过并累加 `skipped_accessible_count`，**绝不创建垃圾破窗单**。
  - 若 `len(events) == 0`：
    - 若 `interceptedCount > 0` -> 返回 **403**；
    - 若全部命中冷却期 -> 返回 **429**；
    - 若 `skippedAccessibleCount > 0`（全部病历均已具备常规访问权）-> 返回 **409**（明确提示 `"该患者所有历史病历您均已具备合法访问权限，无需发起紧急破窗"`）；
    - 绝不记 `SUCCESS` 审计或返回 200 `unlocked_count: 0`。
- **回归测试**：
  - `backend/controller/p1_doctor_clinical_test.go` 新增 `TestEmergencyBatchAccess_SkipsAccessibleRecords_RejectsZeroUnlock_AndDeduplicatesBatchBurst`（含 10 条未授权病历同批破窗不触发 `RULE_WARN_SUSPICIOUS`）。

### Task 1.7：`DOC-12` 急救检索页强制走 `GetByID` + 修复分诊卡临床误导 + `ListPatients` 生命体征权限隔离

- **修改文件**：
  - `backend/controller/medical_controller.go` (`L432-444` `ListPatients` 传入 `userID, role`)
  - `backend/service/medical_query_service.go` (`L707-738` `ListPatientsForCaller`) & `backend/repository/medical_repo.go` (`L409-419` `FindVitalsByPatientIDs` 补查 `doctor_id, hospital_id, department_id, department_name`)
  - `frontend/src/utils/emergencyPatientUtils.ts` (`L8-31` 新增 `normalizeClinicalValue`、`resolveBloodTypeState`、`resolveAllergyState`、`resolveRecordDisplayMeta`)
  - `frontend/src/views/doctor/PatientEmergencySearchView.vue` (`L138-250`, `L959-1083`, `L1292-1364`, `L1563-1566`)
- **接口与行为契约**：
  - `ListPatientsForCaller`：
    - 仅从调用者医生**已获权访问**的病历中提取 `latest_vital_signs`（严格排除 `PRIVATE` 锁与未授权跨院病历；`supervisor` 不返回临床生命体征）；
    - 回填真实 `has_medical_key = (MedicalKeyHash != "" || MedicalKey != "")`。
  - `PatientEmergencySearchView.vue`：
    - `viewRecordDetail(record)` 异步调用 `getRecordDetailApi(record.id)` 获取实时验真后的完整详情与 `files` 并触发 `ACCESS_EVALUATE` 审计；
    - 详情抽屉字段对齐 `activeRecord.status`、`activeRecord.block_height`、`activeRecord.files?.[0]?.ipfs_cid`；
    - 血型为 `"未登记"`/空时明确显示红色警示（`血型未登记 · 输血前必须现场复核`）；过敏史为 `"未登记"` 时显示中性警告（`未登记过敏史 · 用药前须当面核实`）而非绿色“无过敏”；调阅密钥按 `selectedPatient.has_medical_key` 如实渲染；医院与科室字典改从 `listHospitalsApi()` / `listDepartmentsApi()` 动态加载并优先展示 `row.hospital_name` / `row.department_name`。
- **回归测试**：
  - `backend/controller/p1_doctor_clinical_test.go` 断言 `GET /api/v1/patients` 不泄露未授权/`PRIVATE` 病历的生命体征且返回真实 `has_medical_key`；
  - `frontend/src/utils/__tests__/emergencyPatientUtils.spec.ts` 补齐 `"未登记"` 血型/过敏与字段映射单测。

### Task 1.8：`DOC-13` 本地接诊页本院筛选 + 分页拉取 + 仅经治医生可点“终诊”

- **修改文件**：
  - `frontend/src/composables/useDoctorRecordList.ts` (`L16-36`, `L92-125`)
  - `frontend/src/views/doctor/components/EncounterTriageQueuePanel.vue` (`L380-432`, `L795-810`)
- **接口与行为契约**：
  - `useDoctorRecordList.fetchRecords()` 注入 `useAuthStore()`，显式传 `hospital_id: auth.user?.hospital_id` 与分页循环（每页 `page_size: 100`，直至拉全或达到合理上限并暴露分页状态），确保外院记录不再挤掉本院接诊列表。
  - `EncounterTriageQueuePanel.vue` 统一定义 `canFinalizeEncounter(row) = (row.status === 'EXAM_COMPLETED' || row.status === 'INITIAL_DIAGNOSIS') && row.doctor_id === auth.user?.id`，对同事的在诊病历隐藏终诊入口（避免填表后报 403 `COMPLETE_ENCOUNTER_IDOR`）。
- **回归测试**：
  - `frontend/src/composables/__tests__/batch1P0.spec.ts` 新增 `useDoctorRecordList` 传 `hospital_id` 与分页拉取断言。

> **P1-Batch 1 门禁验收**：Go (`go vet` + `go test -p 1 -count=1 ./...`) + Chaincode + Python + Frontend (`vue-tsc` + `vitest` + `vite build`) 全绿后汇报，确认进入 Batch 2。

---

## P1-Batch 2：患者隐私策略、监管状态机（含链码升级）与医技检查单隔离（11 项：`PAT-04`~`09` + `SUP-01`~`04` + `TECH-03`）

### Task 2.1：`SUP-02`（决策 2）监管提前结案后患者异议自动重开 `CLOSED_APPROVED -> UNDER_INVESTIGATION` + 链码升级

- **修改文件**：
  - `chaincode/medical_contract.go` (`L428-479` `UpdateEmergencyStatus`)
  - `chaincode/medical_contract_test.go`（新增重开与 `CLOSED_VIOLATION` 不可逆链码单测）
  - `backend/pkg/blockchain/ledger.go` (`L142-149`, `L314-325` Mock 账本状态机同步)
  - `backend/pkg/blockchain/fabric_gateway.go` (`L505-512`, `L752-766`)
  - `backend/service/emergency_service.go` (`L168-263` `SubmitPatientFeedback`)
  - `backend/repository/emergency_repo.go` (`L110-117` `CountPendingAudits` 计入 `PENDING_AUDIT` + `UNDER_INVESTIGATION`)
  - `frontend/src/views/supervisor/EmergencyAuditView.vue` (`L71-77`, 审核弹窗对 `patient_feedback === 'PENDING'` 展示温和提示 `"患者尚未反馈，结案后若异议将自动重开"`)
  - `frontend/src/composables/useSSE.ts` (`L213-235`) & `frontend/src/layouts/MainLayout.vue` (`L655-670` 新增 `emergency_reopened` 跳转 `/supervisor/emergency`)
- **接口与链码契约**：
  - `chaincode/medical_contract.go` `UpdateEmergencyStatus`（保持 6 参 ABI 稳定）：
    - `CLOSED_VIOLATION` 严格不可逆，任何修改直接报错拒绝；
    - `CLOSED_APPROVED` 仅当 `newStatus == "UNDER_INVESTIGATION"` 且 `punishment == "" || punishment == "NONE"` 且 `strings.HasPrefix(auditComment, "[PATIENT_OBJECTED_REOPEN]")` 时允许重开；其余修改拒绝。
  - `EmergencyService.SubmitPatientFeedback(feedback == "OBJECTED")`：
    - 事务内检测 `event.AuditStatus == "CLOSED_APPROVED"` 时，原子更新 `audit_status = "UNDER_INVESTIGATION"`（并记录重开审计日志），同步撤销 24h 内关联 `AUTH_EMG*`；
    - 事务外调用 `CommitAssetWithCompensation("EMERGENCY_AUDIT", ...)`（传入 `audit_status: "UNDER_INVESTIGATION"`, `supervisor_id: "PATIENT_REOPEN_SYSTEM"`, `audit_comment: "[PATIENT_OBJECTED_REOPEN] " + comment`, `punishment: "NONE"`）上链；
    - 查询全部正常在线 `role = 'supervisor'` 账号并调用 `sse.Default.Publish(supID, NotifyEvent{Type: "emergency_reopened", ...})` 实时告警。
- **回归测试**：
  - `chaincode/medical_contract_test.go`：`TestChaincode_SUP02_ClosedApprovedReopensOnPatientObjection_ViolationImmutable`；
  - `backend/service/emergency_service_batch3_test.go`：`TestSUP02_PatientObjectionReopensClosedApprovedAndRevokes24hFollowup`。

### Task 2.2：`PAT-05`（决策 3）批量开放可选解除单份隐私锁 + `GetRecordByID` 为患者回填 6 个共享字段

- **修改文件**：
  - `backend/service/access_policy_service.go` (`L30-34`, `L113-189`)
  - `backend/controller/access_policy_controller.go` (`L60-94`)
  - `backend/service/medical_query_service.go` (`L291-378` 抽公共辅助 `EnrichRecordSharingForPatient`、`L568-597`)
  - `backend/controller/medical_controller.go` (`L207-288` 仅当 `role == "patient"` 调用 `EnrichRecordSharingForPatient`)
  - `frontend/src/types/access.ts` (`L49-53`) & `frontend/src/api/access.ts` (`L45-47`)
  - `frontend/src/views/patient/PatientRecordsView.vue` (`L321-339`, `L596-772`, `L925-930`, `L983-1003`, `L1099-1152`)
- **接口与行为契约**：
  - `POST /api/v1/medical-records/batch-access-policy` 新增可选入参 `unlock_private_records: bool`（默认 `false`），响应 `Data` 返回 `{ auth, affected_count, skipped_private_count, unlocked_private_count, locked_record_count }`：
    - `unlock_private_records == false`：保留全部单份 `PRIVATE` / 单份专属限制锁，不破坏隐私保护，如实返回 `skipped_private_count`；
    - `unlock_private_records == true`：事务内一并撤销既有单份 `PRIVATE`（及对应单份排他锁），并提交 `REVOKE_AUTH` 链上补偿，返回 `unlocked_private_count`。
  - 前端 `PatientRecordsView.vue`：
    - 批量设置弹窗在非 `PRIVATE` 策略下展示**默认不勾选**的复选框「同时解除已单独锁定的 `PRIVATE`/专属限制病历（当前受影响 N 份）」；勾选提交时弹出二次确认框；未勾选提交后如实展示“已生效，跳过 N 份单独锁定病历”。
    - 点开任意病历详情不再被重置为“私密受控”，权限表单自动回显真实当前策略。
- **回归测试**：
  - `backend/controller/access_policy_override_test.go` 新增 `TestBatchAccessPolicy_DefaultPreservesPrivateLocks_OptInUnlocks` 与 `TestGetRecordByID_PatientIncludesSharingPolicyFields`。

### Task 2.3：`PAT-04` 撤销 `AUTH_EMG*`/设 `PRIVATE` 联动阻断 24h 破窗随访 + 批量破窗通知合并与整批异议

- **修改文件**：
  - `backend/service/access_engine.go` (`L450-522`) & `backend/service/medical_query_service.go` (`L79-83`, `L217-220`) & `backend/repository/emergency_repo.go` (`L178-188`, `L248-255`)
  - `backend/controller/emergency_access_controller.go` (`L118-154` 将 `sse.Default.Publish` 移至循环外聚合推送 1 条)
  - `backend/service/emergency_service.go` (`L168-263` 同 `batch_no` / 同 `(doctor_id, patient_id)` 活跃破窗事件支持整批级联异议与撤销 `AUTH_EMG*`)
  - `frontend/src/composables/useSSE.ts` (`L226-250` 同类型 `break_glass` 弹窗去重替换防刷屏)
  - `frontend/src/views/patient/EmergencyNoticeView.vue` (`L22-96` 展示批次号/同批影响份数与整批异议提示)
- **核心约束**：
  - 24h 破窗随访放行必须**同时满足**：(1) 存在未违规、未异议的 24h `emergency_access_events`；(2) 对应的 `AUTH_EMG*` 仍为 `ACTIVE` 且未过期（一旦患者手动撤销即刻失效！）；(3) 不存在比该破窗事件**更新**（`priv.CreatedAt.After(emg.CreatedAt)`）的 `SINGLE PRIVATE` 隐私锁。
- **回归测试**：
  - `backend/controller/break_glass_followup_test.go` 新增 `TestBreakGlassFollowup_TerminatedImmediatelyAfterRevokingAuthEmgOrSettingPrivate` 与 `TestBatchBreakGlass_ObjectingOneCascadesSiblingEvents`。

### Task 2.4：`PAT-06`、`PAT-07`、`PAT-08` 患者授权校验、待审过期/批量反馈修复与撤销异常/过期治理

- **修改文件**：
  - `backend/controller/authorization_controller.go` (`L26-130` `CreateAuthorization` 校验 `req.Days < 0` 拒绝 400、校验 `end_time > start_time && end_time > now`、校验 `DOCTOR` 存在/`role=='doctor'`/`status=='NORMAL'`/医院启用、校验 `HOSPITAL` 存在且 `status==1`；允许 365 天 + 60 秒时钟容差)
  - `backend/controller/system_controller.go` (`L361-405` `ListHospitals` / `ListDoctors`：当调用方 `role == "patient"` 时仅返回 `status == 1` 启用医院与 `status == 'NORMAL'` 且所属医院启用的医生；`supervisor` 仍可看到 `RESTRICTED` 医生供复权使用)
  - `backend/repository/auth_policy_repo.go` (`L181-191` `FindPendingRequestsByPatient` 过滤 `expire_at > now`；新增 `ExpireElapsedAuthorizations(now)`)
  - `backend/service/cleanup_service.go` (`L41-84`, `L107-119` 定时与启动时批量标记已过期 `ACTIVE` 授权为 `EXPIRED`)
  - `frontend/src/types/access.ts` (`L15` 补齐 `'EXPIRED'`)
  - `frontend/src/views/patient/AuthManagerView.vue`：
    - `L1536-1550`：主动授权统一传 `days`（移除客户端 `start_time`/`end_time` 避免 365d+1s 报错）；
    - `L1381, 1420, 1460, 1502`：`success_count || count` -> `success_count ?? 0`，按 `failed_count` 如实展示部分成功/全部失败明细；
    - `L265-338`：区分渲染 `REVOKE_PENDING` / `REVOKE_FAILED` / `NEEDS_RECONCILIATION` / `EXPIRED`（含 `end_time <= now` 兜底识别），接入已有的 `retryRevokeApi`、`retryAllFailedRevokesApi` 与 `revokeAllAuthorizationsApi` 按钮并展示 `revoke_error`。
- **回归测试**：
  - `backend/controller/authorization_controller_test.go` 新增非法目标/负天数/倒置时间窗/停用医院医生 400 用例及患者下拉过滤用例；
  - `backend/service/cleanup_service_test.go` 新增过期授权自动转 `EXPIRED` 用例；
  - `backend/controller/access_batch_consent_test.go` 新增过期申请不出现在待审列表用例。

### Task 2.5：`PAT-09` 患者档案三态链上徽章、附件/检查单/单份核验与“谁访问过我的数据”审计轨迹页

- **修改文件**：
  - `frontend/src/views/patient/PatientRecordsView.vue` (`L193-194`, `L289-398`：接入 `ChainVerifyBadge` 三态 `verified`/`tampered`/`pending`；详情弹窗新增 `files` 附件预览/下载、`listExamOrdersApi()` 检查单进度区块、以及调用 `verifyRecordApi(id)` 的单份防篡改即时核验结果卡)
  - **新增**：`frontend/src/views/patient/PatientAuditLogView.vue`（复用 `GET /api/v1/audit-logs` 患者隔离视图，展示访问时间、医生/机构、操作类型、结果状态与拦截告警，支持刷新与筛选）
  - `frontend/src/router/index.ts` (`L26-30` 新增 `/patient/audits`, `meta: { roles: ['patient'] }`)
  - `frontend/src/layouts/MainLayout.vue` (`L117-132`, `L796-798` 患者侧栏新增「访问审计轨迹」菜单项与面包屑)

### Task 2.6：`SUP-01`、`SUP-03`、`SUP-04` 监管审核队列修复、复权理由留痕上链与大屏区块字段对齐

- **修改文件**：
  - `frontend/src/views/supervisor/EmergencyAuditView.vue`：
    - `L225, 235`（`SUP-01`）：过滤条件修正为 `'PENDING_AUDIT' || 'PENDING' || 'UNDER_INVESTIGATION'`；
    - `L79, 176, 382-384`（`SUP-03`）：复权下拉仅筛选 `d.status === 'RESTRICTED'`（禁用账号明确提示由系统管理员在用户管理中解封）；仅在违规医生当前仍为 `RESTRICTED` 时启用行内「解除限制」按钮；对 `CLOSED_VIOLATION` 终态禁用「审查裁决」。
  - `backend/service/emergency_service.go` (`L389-428` `LiftDoctorRestriction` — `SUP-03`)：改调 `DefaultAuditService.LogDetailed` 持久化 `Reason: comment`（并同步通过链上补偿锚定含 `reason` 的审计存证）；
  - `chaincode/medical_contract.go` (`L201-215` `AuditRecord` 增加 `Reason string \`json:"reason,omitempty" metadata:",optional"\``) & `backend/pkg/blockchain/fabric_gateway.go` / `ledger.go`（确保向后兼容旧账本）；
  - `frontend/src/views/supervisor/OverviewView.vue` (`L364-389`, `L446-447`, `L475-476` — `SUP-04`)：表格绑定修正为 `row.block_no`、`row.business_type`、`row.business_id`，默认通道/链码修正为 `medicalchannel` / `medical_contract`。
- **回归测试**：
  - `backend/service/emergency_service_batch3_test.go` 断言 `LiftDoctorRestriction` 持久化 `comment` 至 `audit_logs.reason` 并完成链上存证；
  - `chaincode/medical_contract_test.go` 断言含/不含 `reason` 的审计资产均兼容。

### Task 2.7：`TECH-03` 检查单接口权限收口与技师最小知情脱敏

- **修改文件**：
  - `backend/controller/medical_controller.go` (`L482-540` `ListExamOrders`)
  - `backend/service/encounter_service.go` (`L155-229` `ListExamOrders`)
- **接口与行为契约**：
  - `doctor` 查询检查单：先检查医生自身状态非 `DISABLED`；随后逐条校验：仅当 `order.DoctorID == callerID` **或** 该单对应母病历经 `AccessEngine`（严格尊重 `PRIVATE` 锁、DD-02 科室/高年资规则、`RESTRICTED` 限制与患者授权）放行时返回，未获权病历直接过滤不返回！
  - `technician` 查询本院检查单：检查技师状态非 `DISABLED`，遵循最小知情原则**清空非必要临床初诊细节**（`PatientChiefComplaint = ""`、`PatientInitialDiagnosis = ""`、`PatientDiagnosticBasis = ""`、`PatientVitalSigns = ""`），保留检查项目、申请原因、患者姓名/脱敏手机号、开单医生/科室与回传结果附件字段（已核验 `LabCenterView.vue` L273-290 均带 `v-if`，零渲染报错）。
- **回归测试**：
  - `backend/controller/technician_rbac_regression_test.go` 新增 `TestListExamOrders_DoctorRespectsPrivateLockAndDD02_TechnicianReceivesMinimizedFields`。

> **P1-Batch 2 门禁验收**：Go + Chaincode + Python + Frontend 全栈全绿，重点复核**决策 2 (`SUP-02`)** 与**决策 3 (`PAT-05`)** 端到端闭环。

---

## P1-Batch 3：会话状态同步、停用踢出、预设头像与全局 AI 助手修复（6 项：`G-02` ~ `G-07`）

> **批内执行顺序**：先实施 `G-07`（统一演示模式 `must_change_pwd`），再实施 `G-04`（`MainLayout` 挂载调 `getMeApi()`），防止两者耦合误拦演示账号。

### Task 3.1：`G-07` 统一演示模式 `must_change_pwd` 语义

- **修改文件**：
  - `backend/controller/auth_controller.go` (`L74-77`, `L90-98` `Profile`, `L141-253` `UpdateProfile`/`UpdateAvatar`/`UploadAvatar`)：抽公共辅助 `normalizeUserForResponse(u *model.User)`，在 `!config.AppConfig.IsProduction()` 时统一置 `u.MustChangePwd = false`（生产模式下原样返回真实 DB 值）。
- **回归测试**：
  - `backend/controller/auth_controller_test.go` 新增 `TestAuthProfile_DemoModeClearsMustChangePwd_ProductionPreservesIt`。

### Task 3.2：`G-02` 停用账号自动清理会话跳转、放行 `/auth/logout` 拉黑旧令牌、监管封禁断开 SSE

- **修改文件**：
  - `backend/middleware/jwt.go` (`L43-58`, `L79-90`, `L184-190`, `L290-296`)：
    - `isUserDisabled` 拦截响应新增 `Data: gin.H{"reason": "ACCOUNT_DISABLED"}`（保持 `code: 403` 与原中文文案兼容）；
    - 对 `POST /api/v1/auth/logout` 放行 `isUserDisabled` 检查，使停用用户登出时能正常执行 `BlacklistToken` 与 `DisconnectUser`。
  - `backend/service/emergency_service.go` (`L329-344` `AuditEvent`)：当 `punishment == "DISABLED"` 时调用 `sse.Default.DisconnectUser(event.DoctorID)`。
  - `frontend/src/api/client.ts` (`L131-135`)：在 HTTP 403 分支检测到 `data?.data?.reason === 'ACCOUNT_DISABLED'`（或兼容原停用文案）时，防抖执行 `useAuthStore().clearAuth()` + `ElMessage.error(...)` + `router.replace('/login')`。
  - `frontend/src/composables/useSSE.ts` (`L120-145`)：获取 SSE ticket 返回 HTTP 403（账号停用或强改密）时**停止指数退避重连**（不再无限轮询）。
- **回归测试**：
  - `backend/controller/auth_controller_test.go` 新增 `TestDisabledUser_CanLogoutAndBlacklistToken_OtherEndpointsReturn403AccountDisabled`；
  - `frontend/src/api/__tests__/client.spec.ts` 与 `frontend/src/composables/__tests__/useSSE.spec.ts` 新增 403 `ACCOUNT_DISABLED` 踢出与 SSE 停止重连单测。

### Task 3.3：`G-03` 8 款内置医疗预设头像栅格化 PNG 保存 + 对齐上传大小上限

- **修改文件**：
  - `frontend/src/views/PersonalView.vue` (`L805-900`)：移除 `generateOptimizedAvatarBase64` 中 `data:image/svg+xml` 直接短路返回逻辑；保存预设头像时经 Canvas 将 360×360 SVG 预设可靠栅格化为 `image/png` Base64 Data URI 再调用 `updateAvatarApi`（`userProfileUtils.ts` 保持矢量高清预览不破既有单测）。
  - `backend/controller/auth_controller.go` (`L187-253` `UploadAvatar`)：将原始上传上限统一收口为 `const maxAvatarBytes = 1536 * 1024`（1.5MB 二进制 → ≤2MB Base64 Data URI），与 `security.MaxAvatarDataURILength` 严格一致，消除 1.5MB~5MB 中间区间的矛盾报错。
- **回归测试**：
  - `backend/pkg/security/file_validator_test.go` 新增 `TestValidateAvatarDataURI_AcceptsRasterPNG_RejectsSVGAndOversize`。

### Task 3.4：`G-04` 全局状态刷新（`getMeApi()`）与实时状态变更 SSE 同步

- **修改文件**：
  - `backend/controller/system_controller.go` (`L139-144` `UpdateUserStatus`) & `backend/service/emergency_service.go` (`L338-345` `AuditEvent`、`L420-427` `LiftDoctorRestriction`)：账号状态变更（`RESTRICTED` ↔ `NORMAL`）时向目标用户推送 `sse.Default.Publish(uid, NotifyEvent{Type: "user_status_changed", Payload: map[string]any{"status": newStatus}})`。
  - `frontend/src/layouts/MainLayout.vue` (`L537`, `L967-992`)：挂载初始化时（`!auth.user?.must_change_pwd` 或正常态）静默调用 `getMeApi()` 同步最新 `auth.user`（实时更新 `status`、`title`、`hospital_status` 等）；在 SSE 监听回调中收到 `user_status_changed` 时即时调用 `getMeApi()` 刷新状态。

### Task 3.5：`G-05` `/login?force_login=1` 安全清场与 `workspaceTabs` LRU 淘汰/Pinia 闭包修复

- **修改文件**：
  - `frontend/src/stores/auth.ts` (`L67-90`)：`setAuth(newToken, newUser)` 检测到切换用户或已有旧 Token 时自动先清理旧诊疗草稿并调用 `notifyAuthCleared()`。
  - `frontend/src/views/LoginView.vue` (`L570-587`, `L623-655`)：当以 `force_login=1` 进入或登录提交前存在旧 `auth.token` 时，先静默调用 `logoutApi()` 拉黑旧 JWT 并执行 `auth.clearAuth()`，杜绝旧医生令牌与诊疗草稿残留。
  - `frontend/src/stores/workspaceTabs.ts` (`L30-44`, `L71-83`, `L168-174`)：
    - 移除模块级 `let authClearHookRegistered = false`，改为在 store 初始化时注册 `onAuthCleared` 并在 `onScopeDispose`（或覆盖当前活跃回调引用）正确解绑，彻底解决多 Pinia 实例闭包悬空；
    - LRU 淘汰与 `onAuthCleared` / `clearRouteSubTabs` 清理标签时统一安全调用 `evicted.onClose?.()`，释放患者快照 Map。
- **回归测试**：
  - `frontend/src/stores/__tests__/workspaceTabs.spec.ts` 新增「LRU 淘汰触发 `onClose` 回调」与「多 Pinia 实例 `onAuthCleared` 隔离」单测。

### Task 3.6：`G-06` AI 助手紧急事件查询 Tool/意图补全、姓名提取增强、`VITE_AI_BASE_URL` 与独立 Axios 实例隔离

- **修改文件**：
  - `ai_agent/tools.py` (`L119-139` `ROLE_TOOL_ALLOWLIST` 新增 `query_emergency_events` 允许 `supervisor`, `admin`, `patient`；`ControlledMedicalTools` & `AsyncControlledMedicalTools` 实现 `query_emergency_events(status="")` 调用 `GET /api/v1/supervisor/emergency-events`)
  - `ai_agent/agent.py` (`L58-119`, `L213-278`, `L369-374`, `L518-763`)：
    - 注册第 6 个受控工具 `query_emergency_events` 及输出白名单/格式化分支；
    - 补全规则引擎意图：监管 `'查看待审核的紧急访问事件'` -> 调 `query_emergency_events(status="PENDING_AUDIT")`；患者 `'查看近期有没有紧急破窗调阅通知'` -> 调 `query_emergency_events()`；医生 `'查询本院近期接诊记录'` -> 直接调 `search_medical_records(keyword="")`（按医生本院范围拉取近期病历，不再误返 `NEED_PARAMETER`）；
    - 放宽姓名提取正则（补充 `查询|查看|检索` 前缀，并从合理中文姓名句式提取而非仅靠 8 人硬编码表），确保 `'查询林秀芝最近的检查记录'` 等任意种子患者均能命中。
  - `frontend/src/api/ai.ts` (`L1-49`)：
    - 独立创建 `aiClient = axios.create({ timeout: 30000 })`（附加 `Authorization` 与 `X-Request-ID`，**严禁复用主站 401 全局登出拦截器**），AI 401/403 原样交由 `AiAssistantDialog.vue` 展示对话内友好提示；
    - 修正 `VITE_AI_BASE_URL` 路径拼接：统一规范化为 `${base}/api/v1/ai/chat`（兼容已有 `/api/v1/ai` 或纯域名 `http://127.0.0.1:8000`）。
- **回归测试**：
  - `ai_agent/test_agent.py` 与 `ai_agent/test_ai_boundary.py` 新增监管/患者/医生全内置快捷词测试 + `technician` 严格拒绝 `query_emergency_events` 测试；
  - 新增 `frontend/src/api/__tests__/ai.spec.ts` 断言 `VITE_AI_BASE_URL` 路径拼接与 AI 401 绝不调用 `clearAuth()`。

> **P1-Batch 3 门禁验收**：Go + Chaincode + Python（含新增 AI 快捷词与角色隔离用例）+ Frontend 全栈全绿。

---

## P1-Batch 4：系统管理员用户/医院治理闭环与路由守卫修复（4 项：`ADM-02` ~ `ADM-05`）

### Task 4.1：`ADM-02` 非临床角色强制清零院科与默认职称 + 患者查询检查单不附带 `hospital_id`

- **修改文件**：
  - `frontend/src/views/admin/UserManagementView.vue` (`L493-501`, `L608-618`, `L744-759`, `L946-991`)：切换非临床角色（`patient`/`supervisor`/`admin`）时清零 `hospital_id = 0, department_id = 0, title = ''`，提交载荷按角色裁剪。
  - `backend/controller/system_controller.go` (`L236-359` `CreateUser`)：后端兜底——当 `dto.Role` 为 `patient`/`supervisor`/`admin` 时强制 `HospitalID = 0, DepartmentID = 0`（对 `patient` 清空临床职称默认值）。
  - `backend/controller/medical_controller.go` (`L498-522` `ListExamOrders`)：`role == "patient"` 走独立分支保持 `hospitalID = 0`，跨全网医院返回患者本人的所有检查单。
- **回归测试**：
  - `backend/controller/p1_admin_governance_test.go` 新增「新建患者带脏 `hospital_id=1` 被自动清零且跨院检查单全部可见」测试。

### Task 4.2：`ADM-03` 建号院科与身份去重校验、修复 0 科室回落、新增管理员编辑用户与手动解锁接口（黄金路由 89 → 91）

- **修改文件**：
  - `backend/repository/user_repo.go` (`L396-421` 新增 `UserExistsByPhone(phone string, excludeID uint64) bool`)
  - `backend/controller/system_controller.go`：
    - `CreateUser` (`L236-359`)：对 **`doctor` 与 `technician`** 统一校验 `HospitalID > 0`、医院存在且 **`hosp.Status == 1`**、若传 `DepartmentID > 0`（`technician` 必填）则科室存在且 `dept.HospitalID == dto.HospitalID`；对非空 `id_card` 与非空 `phone` 查重（冲突返 409/400）；对重复 `username` 友好返 409。
    - 新增 `UpdateUser` (`PUT /api/v1/system/users/:id`)：允许管理员修改 `real_name`, `hospital_id`, `department_id`, `title`, `phone`, `id_card`（按目标用户角色执行相同院科启用/归属与非空手机号/身份证查重校验，记 `UPDATE_USER` 审计）。
    - 新增 `UnlockUser` (`POST /api/v1/system/users/:id/unlock`)：清零 `failed_login_count = 0, locked_until = nil`，记 `UNLOCK_USER` 审计。
  - `backend/router/router.go` (`L132-134`)：
    - `authGroup.PUT("/system/users/:id", middleware.RequireRoles("admin"), middleware.RateLimitMiddleware(30, time.Minute), controller.DefaultSystemController.UpdateUser)`
    - `authGroup.POST("/system/users/:id/unlock", middleware.RequireRoles("admin"), middleware.RateLimitMiddleware(20, time.Minute), controller.DefaultSystemController.UnlockUser)`
  - `tests/golden/routes.txt`：按字典序新增上述 2 条路由（89 → **91 条**）。
  - `frontend/src/types/user.ts` (`L8-29` `User` 新增 `locked_until?: string | null`、`hospital_status?: number` 及 `UpdateUserReq`)
  - `frontend/src/api/system.ts` (`L67-85` 新增 `updateUserApi` 与 `unlockUserApi`)
  - `frontend/src/views/admin/UserManagementView.vue`：
    - `L647-656`, `L746`：修复 `filteredCreateDepartments`（当所选医院 0 科室时返回空数组 `[]` 并提示“该医院尚未配置科室”，绝不回落全网其他医院科室！）；建号医院下拉禁用停用医院（`status === 0`）；
    - 状态列与抽屉补齐登录锁定徽章（`isUserLocked(row)`），操作列与抽屉新增「编辑资料」弹窗与「解除锁定」按钮（锁定态可见）。
- **回归测试**：
  - `backend/controller/p1_admin_governance_test.go`：验证建号停用医院/跨院科室/重复手机号身份证拦截、`PUT /system/users/:id`（非管理员 403、管理员 200 调科改职称）、`POST /system/users/:id/unlock` 解锁连续 5 次输错锁定的用户后成功登录；
  - `backend/router/router_golden_test.go`：`TestGoldenRoutes` 91 条路由全绿。

### Task 4.3：`ADM-04`（严格遵守红线 3）停用医院业务写/接单/调阅闭环拦截（不拦登录）+ 个人中心与顶栏警示

- **修改文件**：
  - `backend/model/user.go` (`L31-45` 增加 `HospitalStatus *int8 \`gorm:"-" json:"hospital_status,omitempty"\``)
  - `backend/service/auth_service.go` (`L274-278`, `L315-319`, `L457-461`, `L511-515`, `L628-632`)：在填充 `HospitalName` 处同步赋值 `st := hosp.Status; user.HospitalStatus = &st`（**保持 `LoginWithContext` 与 `JWTAuthMiddleware` 允许登录，绝不违反红线 3**）。
  - `backend/service/encounter_service.go`：
    - 抽内部复用校验 `ensureHospitalActiveForActor(actorHospitalID, orderHospitalID uint64) error`，在 `CreateEncounterInitial` (`L45-55`)、`ProcessExamOrder` (`L232-245`)、`CompleteExamOrder` (`L282-295`)、`CompleteEncounterFinal` (`L548-571`) 统一拦截停用医院并返回 `ErrEncounterDoctorDisabled`。
  - `backend/service/medical_upload_service.go` (`L54-70` `UploadRecord`)：校验医生状态非 `DISABLED` 且所属医院 `Status == 1`，否则返回 `ErrEncounterDoctorDisabled`。
  - `backend/controller/medical_controller.go`：
    - `Upload` (`L128`)、`CreateEncounterInitial` (`L462`)、`ProcessExamOrder` (`L576`)、`CompleteExamOrder` (`L674`) 将 `errors.Is(err, service.ErrEncounterDoctorDisabled)` 统一映射为 **HTTP 403**；
    - `ListExamOrders` (`L482-540`) 与 `retrieveAndDecryptMedicalFile` 技师分支 (`L787-810`)：校验调用者医院 `Status == 1`，停用医院返回 **HTTP 403**；
    - `List` (`L139-205`) & `ListPatients` (`L432-444`)：对所属医院已停用的 `doctor` 返回 **HTTP 403**（明确提示“所属医疗机构已停用，暂停临床病历与患者目录调阅”）。
  - `frontend/src/layouts/MainLayout.vue` (`L460-470`, `L515-521`) & `frontend/src/views/PersonalView.vue` (`L20-36`)：当 `auth.user?.hospital_status === 0` 时展示醒目 `el-alert`（`"您所属医疗机构（${hospital_name}）已被管理员停用，当前仅可查看个人档案，临床接诊、检查回传与病历调阅已暂停"`）。
- **回归测试**：
  - `backend/controller/p1_admin_governance_test.go`：`TestDisabledHospital_RedLine3_AllowsLoginAndProfile_BlocksClinicalWritesExamOrdersAndQueries`（断言停用医院的医生与技师 `POST /auth/login` 与 `GET /auth/profile` 返回 **200** 且 `hospital_status == 0`，而初诊/直传/领单/回传/终诊/检查单列表/技师附件查阅/病历列表全部返回 **403**）。

### Task 4.4：`ADM-05` 监控大屏“紧急访问”KPI 卡片仅对 `supervisor` 开放跳转

- **修改文件**：
  - `frontend/src/views/supervisor/OverviewView.vue` (`L106-117`, `L407-431`)：引入 `useAuthStore()`，定义 `canOpenEmergencyAudit = computed(() => auth.user?.role === 'supervisor')`，仅在 `canOpenEmergencyAudit` 为真时启用 `cursor-pointer`、跳转箭头与 `router.push('/supervisor/emergency')`，消除 `admin` 点击后被路由守卫弹回 `/admin/users` 的体验断点。

> **P1 终验全栈门禁**：Go (`go vet` + `go test -p 1 -count=1 ./...`，含 91 条黄金路由与全套红线回归) + Chaincode + Python + Frontend (`vue-tsc` + `vitest` + `vite build`) 全部绿灯后，进入 P2 文件级计划细化。
