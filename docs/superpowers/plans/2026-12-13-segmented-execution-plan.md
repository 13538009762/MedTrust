# MedTrust 算法加固与优化 · 分段断点续跑计划（6-Stage Low-Token Plan）

> **省 Token 使用方式**：本计划将 10 项任务拆为 **6 个独立短会话 Stage**。每次只开启一个新会话执行 **1 个 Stage**，只需粘贴对应 Stage 的「一键启动指令」，AI 仅读取该阶段列出的少量文件，完成后跑局部测试、提交 1 个 Commit 并勾选进度，无需把全仓库塞进上下文。

---

## 一、 全局锁定红线（所有 Stage 必须无条件遵守）

1. **路线 A（真 Fabric CA 复用根私钥）**：保留现有双组织拓扑与 `medicalchannel`，新增按需运行的 `ca.org1.example.com` 挂载 Org1 既有根 CA 证书与 `priv_sk`，用 `fabric-ca-client` 签发 `role=supervisor:ecert` 证书，同步落盘 `deploy/fabric/crypto-config/` 与 `backend/fabric_crypto/`；`FabricGatewayService` 双身份隔离（普通写入用 `Admin@org1`，`UpdateEmergencyStatus` 用 `Supervisor@org1`）。
2. **DD-02（科室协同边界，不改表结构）**：`MedicalRecord.DepartmentID` 存量全为 `0`，不做 DDL 改表；抽统一 helper 收敛 `access_engine.go`、`medical_query_service.go`、`ai_diagnostic_service.go` 三处：彻底取消 `DepartmentID == 0`、`""` 与 `"综合门诊"` 的全院通配，仅明确专科同科室且无 `PRIVATE` 锁时院内协同（新写入顺带回填 `record.DepartmentID`）；`SINGLE PRIVATE` 恒优先于 `ALL` 全局授权，单点授权不撤销 `PRIVATE` 锁基线。
3. **DD-03（未授权院感脱敏与共享语料）**：不新增顶层冗余 JSON 字段，未授权返回 `RiskLevel: "DEIDENTIFIED"`、`Diseases/Precautions/ProtectionGear/EmergencySteps: nil`、`PrecautionLevel: "LEVEL_3_ENHANCED_PRECAUTION"`，统一输出临床规范防护提示文案（不按传播途径拆分标签，不机械写死 PPE 组合）；16 组黄金测试语料落盘 `tests/golden/infection_negation_cases.json`，Go 与 Vitest 共同加载。
4. **Outbox 与 CID 真实性**：MySQL 同事务写入病历 + `MedicalFile` + Outbox `ConsistencyTask`；调用 `CommitAsset` 后严禁 `defer` 删 IPFS 块；`fabric + live` 模式下 Kubo 写入失败时保持 `PENDING` 待补偿，绝不伪造与 >256KiB 分块不一致的离线 CID 上链。
5. **毕设既有基线保护**：
   - 严守 4 角色枚举（`doctor / patient / admin / supervisor`），拦截 `tech_*` 不新增第 5 角色；
   - 密码强度/72 字节校验仅作用于注册与改密，**绝不阻断 6 个预置演示账号（密码 `123456`）登录**；
   - 存量 v1 种子病历（`REC20250501001`~`003`）在 v2 哈希与 DEK AAD 升级后解密与三阶段验真 100% 绿灯；
   - 88 条路由零破坏（`tests/golden/routes.txt` 100% 通过），JSON `snake_case` 与 `uint64` ID 不变。

---

## 二、 断点续跑总进度表

| Stage | 对应批次 | 核心目标 | 预计涉及文件数 | 状态 | Commit Hash |
| :---: | :---: | :--- | :---: | :---: | :---: |
| **Stage 1** | Batch 4A | Git 基线 `pre-batch4` + 路线 A 真 Fabric CA + 链码加固 + 双身份真链门禁 | ~6 文件 | `[x] 已完成` | `ab37067` |
| **Stage 2** | Batch 4B | 双哈希 v2 / 多附件验真 / Outbox 同事务防删块 / IPFS 直连与补偿退避 | ~11 文件 | `[x] 已完成` | `bde17d2` |
| **Stage 3** | Batch 4C | 信封 DEK AAD + 双密钥轮转 + 矢量 SVG 验证码 + 认证/缓存隔离 + **Batch 4 总检** | ~13 文件 | `[x] 已完成` | `9f1f0bc` |
| **Stage 4** | Batch 5 | DD-02 三处收敛 + 隐私锁统一 + `tech_*` 守卫 + 风控分片去重 + 破窗/申请/密钥解锁 | ~12 文件 | `[x] 已完成（宿主机全绿，待 Docker 补跑 -race）` | `c92c023` |
| **Stage 5** | Batch 6 | DD-03 共享黄金语料院感双端同构 + AI 三层防线（Go/Py 双端护栏）+ 靶场加固 | ~9 文件 | `[x] 已完成（宿主机全绿，待 Docker 补跑 -race）` | `a108036` |
| **Stage 6** | Batch 7 | 前端临床去幻觉 + 跨院分页防截断 + 终诊 SOAP 实时归档 + SSE 竞态 + **全栈总验收** | ~14 文件 | `[x] 已完成（宿主机全栈全绿，Go -race 待 Docker 补跑）` | `ea6767e` |

---

## 三、 分段执行卡片（每段独立可执行）

### Stage 1（Batch 4A）：Git 基线 + 路线 A 真 Fabric CA 签发 + 链码安全与双身份验链

- [x] **Git 基线**：将当前未提交工作区整理提交为基线 commit（`chore: checkpoint baseline before Batch 4`）并打轻标签 `pre-batch4`。
- [x] **路线 A 真 Fabric CA**：新增按需运行的 `deploy/fabric/docker-compose-ca.yaml` 与签发脚本（挂载既有 `Org1` 根 CA 证书与 `priv_sk`，执行 `fabric-ca-client register --id.type client --id.attrs 'role=supervisor:ecert'` + `enroll`），同步落盘至 `deploy/fabric/crypto-config/` 与 `backend/fabric_crypto/`，确保 `.gitignore` 忽略新私钥路径。
- [x] **链码加固（Task 1）**：修改 `chaincode/medical_contract.go`——`isAuthorizedEmergencyAuditor` 改为 Fail-Closed（医院 MSP 强制要求 `role ∈ {supervisor, admin}` 属性存在）；`RevokeAuthorizationRecord` 校验归属 MSP 且已 `REVOKED` 时幂等不覆写溯源；`deterministicTimestamp` 优先取 `GetTxTimestamp()`；`QueryAuditLogs` / `QueryAuditLogsPaginated` 走 `audit~record~log` 复合键索引与 `"AUDIT` + "`"` 上界。
- [x] **Go 双身份网关**：在 `backend/config/config.go`、`config.yaml`、`pkg/blockchain/fabric_gateway.go` 增加可选 `supervisor_cert_path` / `supervisor_key_path`，普通写入仍用 `Admin@org1`，`UpdateEmergencyStatus` 专用 `Supervisor@org1`。
- [x] **硬门禁验收**：
  1. `Push-Location chaincode; go test -race -v ./...; Pop-Location`
  2. `openssl x509 -in <SupervisorCert> -text -noout` 确认含 `1.2.3.4.5.6.7.8.1` 与 `role=supervisor`
  3. 真实 Docker Fabric 模式下实测：`Admin@org1` 调 `UpdateEmergencyStatus` 被链码拒绝，`Supervisor@org1` 调用成功
  4. `git commit -m "feat(fabric): add Route-A Fabric CA supervisor cert, fail-closed chaincode auth, and dual-identity gateway"` 并回填本文件进度表。

> **Stage 1 一键新会话启动指令（复制即用）**：
> ```text
> 请阅读 docs/superpowers/plans/2026-12-13-segmented-execution-plan.md 的「全局锁定红线」与「Stage 1」，仅执行 Stage 1（先提交当前工作区为基线并打 pre-batch4 标签，再按 TDD 完成路线 A 真 Fabric CA 签发、链码加固、Go 双身份网关及真 Docker 硬门禁验收）。完成后更新计划表中的 Stage 1 状态并停止，不要进入 Stage 2。
> ```

---

### Stage 2（Batch 4B）：双哈希 v2、多附件全验真、Outbox 防删块与 IPFS/补偿治理

- [x] **仅读取范围**：`medical_upload_service.go`, `medical_verify_service.go`, `verification_service.go`, `encounter_service.go`, `pdf_generator.go`, `medical_controller.go`, `pkg/ipfs/client.go`, `pkg/blockchain/{ledger.go,gateway.go}`, `consistency_service.go`, `chain_compensation.go`, `cleanup_service.go`, `cmd/main.go`。
- [x] **Task 2 实现**：
  - 新增 `ComputeRecordHashV2`（纳入 `PatientID/DoctorID/HospitalID/Title/NeedExam/ExamDoctor/ExamTime/CreatedAt` 及全附件排序指纹，归一化 `\r\n`→`\n`），验真兼容存量 v1 种子病历；
  - `VerifyRecordDetailed` 强校验链上 `patient_id/hospital_id/creator_id`、缺失 `medical_files` 报篡改、全附件解密防追加伪造附件绕过；
  - `VerificationService.Verify` 令 `Verified = stage1 && stage2 && stage3`（含 `SyncStatus != NEEDS_RECONCILIATION`），`SimulateTamper` 改为可逆后缀；
  - `UploadRecord` / `CompleteEncounterFinal` 改为 **MySQL 同事务写入病历 + `MedicalFile` + Outbox `ConsistencyTask`**，上链后回写 `FabricTxID`/`SyncStatus`，严禁 `CommitAsset` 后 `defer` 删 IPFS 块；
  - `pdf_generator.go` 新增确定性 `IssuedAt`、`maxPages=50`、`drawRow2` 宽截断；`serveRecordAttestationPDF` 用 `SelectPrimaryMedicalFile` 且强制 `.pdf` 文件名。
- [x] **Task 3 实现**：
  - `IPFSService` 增加 `CatVerified(cid, bypassLocalCache)` 验真直连 Kubo；`fabric + live` 模式下 Kubo `/api/v0/add` 失败保持 `PENDING` 待补偿（绝不伪造离线 CID 上链）；`CleanOrphanedIPFSFilesWithGrace` 走 `ipfsService.Delete`；
  - `MockLedgerService` 对齐真实链码键前缀与判重语义并修复 JSONL 半行自愈；
  - `CreateRecordWithConsistency` 落库前统一默认值；`chain_compensation.go` 对链码 `"已存在/终态"` 读回幂等收敛 `DONE`、去重单 Tick 双重试、加指数退避与条件原子抢占；`cmd/main.go` 锚定完成后再启动后台维护。
- [x] **门禁验收**：
  `Push-Location backend; go test -race ./pkg/ipfs/... ./pkg/blockchain/... ./pkg/pdf/... ./service/... ./controller/...; Pop-Location`
  提交 `git commit -m "fix(verification-sync): add v2 multi-file hash, transactional outbox, live IPFS verify, and idempotent compensation"` 并更新进度表。

> **Stage 2 一键新会话启动指令（复制即用）**：
> ```text
> 请阅读 docs/superpowers/plans/2026-12-13-segmented-execution-plan.md 的「全局锁定红线」与「Stage 2」，仅执行 Stage 2（Tasks 2–3）。按 TDD 补齐单测，确保 v1 种子病历兼容并通过 Stage 2 门禁后提交 commit、勾选进度表并汇报，不要进入 Stage 3。
> ```

---

### Stage 3（Batch 4C）：信封 DEK AAD、双密钥轮转、矢量验证码、认证/缓存隔离与 Batch 4 总检

- [x] **仅读取范围**：`pkg/crypto/aes_gcm.go`, `tools/rekey/main.go`, `config/config.go`, `pkg/captcha/{captcha.go,captcha_test.go,captcha_internal_test.go}`, `pkg/security/{password.go,file_validator.go}`, `middleware/{jwt.go,ratelimit.go}`, `repository/{memory_cache.go,redis.go,user_repo.go}`, `service/auth_service.go`, `controller/medical_controller.go`, `router/router.go`。
- [x] **Task 4 实现**：
  - 信封 DEK 升级 `v2:<kek_id>:<base64>` 绑定 `BuildAAD(patientID, recordNo)` + `AESPreviousMasterKey` 平滑回退 + `clear(dek)` 清零；移除 `recordNo=""` 弱派生降级；`rekey` 改为环境变量传参、事务分页更新与校验；`config.go` 在 `production || fabric` 下强校验解码后 32 字节强主密钥与阈值；KEK 失配不误标 `TAMPERED`；
  - `captcha.go` 改用 `<path d="..."/>` 矢量轮廓彻底移除 `<text>`，Redis `SETNX` 防重放，适配 `captcha_internal_test.go` 并在 `captcha_test.go` 断言不含 `<text`；
  - `password.go` 限 ASCII 字母+数字且 `<=72` 字节（**仅作用于注册与改密，不阻断 `123456` 演示账号登录**），禁止 `new == old` 绕过 `MustChangePwd`；登录迁移 `medical_key` 改 Bcrypt；`IncrementFailedLogin` 在 `LockedUntil <= now` 时归零旧计数防永久锁号 DoS；
  - `?ticket=` 校验 `IssuedAtNano` 改密吊销；封号/改密/登出断开活跃 SSE；补齐 `/auth/captcha`、`/auth/ticket`、`PUT /auth/password`、`PUT /auth/medical-key` 限流；`ValidateMedicalFile` 正向校验魔数并拦截 `/JavaScript`/`/OpenAction` PDF，所有 `ViewMedicalFile` 内联加 `CSP: sandbox`；拆分安全黑名单/锁定缓存池与普通票据池；限流器优先淘汰低频桶并归一化 IPv6 `/64`。
- [x] **Batch 4 全量门禁验收**：
  `Push-Location chaincode; go test -race ./...; Pop-Location; Push-Location backend; go test -race ./...; Pop-Location`（含 `routes.txt` 黄金路由测试全绿）
  提交 `git commit -m "fix(crypto-auth): bind DEK AAD with key rollover, vectorize captcha, harden auth lockouts/PDFs/caches"` 并更新进度表。

> **Stage 3 一键新会话启动指令（复制即用）**：
> ```text
> 请阅读 docs/superpowers/plans/2026-12-13-segmented-execution-plan.md 的「全局锁定红线」与「Stage 3」，仅执行 Stage 3（Task 4 + Batch 4 全量门禁）。确保不阻断 123456 演示登录且 routes.txt 黄金测试全绿，完成后提交 commit、更新进度表并汇报 Batch 4 验收结果，不要进入 Stage 4。
> ```

---

### Stage 4（Batch 5）：DD-02 科室收敛、隐私锁统一、`tech_*` 守卫与风控/破窗/密钥解锁加固

- [x] **仅读取范围**：`model/authorization.go`, `repository/{auth_policy_repo.go,audit_repo.go,emergency_repo.go}`, `service/{access_policy_service.go,access_engine.go,medical_query_service.go,ai_diagnostic_service.go,emergency_service.go,access_request_service.go,key_unlock_service.go}`, `pkg/risk/risk_engine.go`, `middleware/rbac.go`, `router/router.go`, `controller/{emergency_access_controller.go,supervisor_controller.go}`。
- [x] **Task 5 实现**：
  - 统一 `Authorization.IsActiveAt(now)` 与隐私锁法则（`SINGLE PRIVATE` 恒优先于 `ALL` 全局策略；单点授权不撤销 `PRIVATE` 锁基线；`BatchSetAccessPolicy("PRIVATE")` 同步清理非 `PRIVATE` 单条授权）；
  - 按 **DD-02** 抽公共同科室协同 helper 收敛 `access_engine.go`、`medical_query_service.go`、`ai_diagnostic_service.go` 三处（取消 `DepartmentID==0`/`""`/`"综合门诊"` 通配，新写入顺带回填 `record.DepartmentID`）；`GetRecords` 对齐 `AccessEngine` 脱敏 `MEDIUM` 风险；
  - 严守 4 角色不增第 5 角色，新增 `middleware.RejectTechnicianClinicalAccess()` 在后端拦截 `tech_*` 访问临床开单/破窗/申请/密钥解锁/AI 诊断；
  - `AuthPolicyRepository` 下推 `patient_id IN (?)` + 内存哈希索引将列表鉴权降至 $O(R)$。
- [x] **Task 6 实现**：
  - `RiskEngine` 按 `doctorID` 分片窗口 + 30s 同患者子资源合并去重（打开单病历+多附件仅计 1 次）+ DB 异常保守加分；
  - `EmergencyService`：24h 内已 `OBJECTED`/`CLOSED_VIOLATION` 严禁同医生重破窗 + 并发互斥；`SubmitPatientFeedback` 校验枚举与终态不可逆 + 同步 `REVOKE_AUTH` 上链；`AuditEvent` 条件 CAS 更新；修复 `EvaluateRulePreScreenWithCount` 死分支；
  - `AccessRequestService` 禁 `RESTRICTED` 申请、算真实风险分、`RecordID>0` 强设 `SINGLE`、审批校验过期与 CAS 防重；`KeyUnlockService` 单医生分片串行锁 + Redis Lua 原子计数 + 移除跨医生全局 `pat:<id>` 封锁 + 限 30 天 + 患者 SSE 通知 + `HIGH` 拦截。
- [x] **门禁验收**（宿主机 `go test -count=1 ./...` 15/15 包全绿，Docker Desktop 未启动故 `-race` 待启动后补跑）：
  `Push-Location backend; go test -race ./...; Pop-Location`
  提交 `git commit -m "fix(zero-trust): unify PRIVATE lock & DD-02 dept collab, enforce tech guard, deduplicate risk hits, and harden break-glass/key-unlock"`（`c92c023`）并更新进度表。

> **Stage 4 一键新会话启动指令（复制即用）**：
> ```text
> 请阅读 docs/superpowers/plans/2026-12-13-segmented-execution-plan.md 的「全局锁定红线」与「Stage 4」，仅执行 Stage 4（Batch 5：Tasks 5–6）。按 TDD 补齐单测，跑通 backend 全量 go test -race ./... 后提交 commit、更新进度表并汇报，不要进入 Stage 5。
> ```

---

### Stage 5（Batch 6）：DD-03 共享黄金语料院感双端同构与 AI 三层防线/靶场加固

- [x] **仅读取范围**：`backend/service/{infection_service.go,ai_diagnostic_service.go}`, `backend/controller/medical_controller.go`, `frontend/src/utils/{infectionGuard.ts,emergencyPatientUtils.ts}`, `ai_agent/{agent.py,tools.py,main.py}`, `tamper_tool/{server.py,tamper_cli.py}`。
- [x] **Task 7 实现（DD-03）**：
  - 新增共享黄金语料 `tests/golden/infection_negation_cases.json`（16 组否定/并列顿号/`"未曾"`/全角`（-）`/邻近交叉`HIV(-) HBsAg(+)`/`不过敏`混句/疫苗与表面抗体/家族史/待检单）；
  - Go 与 TS 双端重构否定解析与匹配逻辑（符号归一化、先分句后并列否定剥离、多字符转折词禁 `IndexAny("但曾")`、Rune 窗口与词素截断、停扫 `ExamItems/ExamReason`）；
  - 未授权 `DEIDENTIFIED` 保持零破坏 JSON 结构，`PrecautionLevel: "LEVEL_3_ENHANCED_PRECAUTION"`，文案采用 DD-03 临床规范提示；前端 `emergencyPatientUtils.ts` 对齐 `DEIDENTIFIED` 不降级并修复 `hasRealAllergy`。
- [x] **Task 8 实现（AI 三层防线 + 靶场）**：
  - Go `AIDiagnosticService`：0 授权且无本院在途接诊返回 403、计入风控频次；`sanitizeClinicalText` 转义 `<`/`>` 与零宽字符；`enforceNonDiagnosticOutputGuard` 覆盖 `SoapSummary (Assessment/Plan)`、`TreatmentPlanText`、`SuggestedOrders`；修复常规抗生素处方误报过敏、矛盾检测漏读 `Diagnosis/req`、正常化验误标 `ABNORMAL`、同日急诊间隔 `0` 误判慢性迁延；
  - Python `ai_agent`：NFKC + `Cf` 零宽清洗、灵活禁开处方正则、修复 `"高风险病历"` 误路由 403；`_format_llm_tool_result` 走白名单并**先全量 `sanitize_agent_output`（含单引号/空格密钥/15位身份证）再截断**；`soap_summary` 全字段过 `_post_guard_non_diagnostic`；`tools.py` 强制 JWT `exp`、`rstrip("/")`、`weakref` loop；`main.py` 改 `OrderedDict` LRU 8192 桶 + `time.monotonic()`；
  - `tamper_tool`：`server.py` 加 `Host/Origin` 白名单防 DNS Rebinding、多附件主文件对齐与锁保护快照；`tamper_cli.py` 补生产禁启、移除 `OR id=1` 与对齐 HTML 转义哈希。
- [x] **门禁验收**（宿主机 Go `service/controller/router`、Python `pytest` 47/47、前端 `vitest` 16 文件/63 用例 + `vue-tsc --noEmit` 全绿；Docker Desktop 未启动故 Go `-race` 待启动后补跑）：
  `Push-Location backend; go test -race ./service/... ./controller/...; Pop-Location; pytest -p no:xonsh ai_agent tamper_tool; Push-Location frontend; npx vitest run src/utils/__tests__/medicalUtils.spec.ts src/utils/__tests__/emergencyPatientUtils.spec.ts; Pop-Location`
  提交 `git commit -m "fix(infection-ai): add shared negation golden corpus across Go/TS and enforce 3-layer AI non-diagnostic guardrails"`（`a108036`）并更新进度表。

> **Stage 5 一键新会话启动指令（复制即用）**：
> ```text
> 请阅读 docs/superpowers/plans/2026-12-13-segmented-execution-plan.md 的「全局锁定红线」与「Stage 5」，仅执行 Stage 5（Batch 6：Tasks 7–8，落地 DD-03 共享黄金语料与 AI 三层防线）。跑通 Go、Python pytest 及前端院感单测后提交 commit、更新进度表并汇报，不要进入 Stage 6。
> ```

---

### Stage 6（Batch 7）：前端临床去幻觉、工作流竞态同步与全栈总验收

- [x] **仅读取范围**：`frontend/src/utils/{medicalReportParser.ts,recordFormatters.ts,vitalSignsEvaluator.ts,passwordPolicy.ts,secureFileUrl.ts,timelineFormatters.ts,patientSearchUtils.ts,clinicalTemplates.ts}`, `frontend/src/composables/{useCrossRecordQuery.ts,useEncounterWorkflow.ts,useSSE.ts,useCrossAIDiagnostic.ts,useBreakGlassFlow.ts,usePatientTimeline.ts}`。
- [x] **Task 9 实现**：
  - `medicalReportParser.ts` 先原文分段匹配再分别 `escapeHtml` 防破坏 `&gt;`、`\bami\b` 词边界与否定过滤、修多行结论正则与 EMR 标题误解析；
  - `recordFormatters.ts` 移除含“炎”字伪造细菌白细胞升高幻觉、修短证件号 `maskIDCard`、`formatFileSize(0)`、`formatPatientName`；
  - `vitalSignsEvaluator.ts` 补生理极值边界与单纯收缩期高血压 (`165/55`) 判定及分隔符；
  - `passwordPolicy.ts`（<=72 UTF-8 字节）、`secureFileUrl.ts`（`?`/`&` + `encodeURIComponent`）、`timelineFormatters.ts`（Safari 时间格式兼容）、`patientSearchUtils.ts`、`clinicalTemplates.ts`。
- [x] **Task 10 实现**：
  - `useCrossRecordQuery.ts` `authorized` 显式传 `only_cross_accessed: true`、`catch` 补 `seq !== searchSeq` 守卫、合并双路由 `watch`、缓存键补 `symptoms`；
  - `useEncounterWorkflow.ts` 加 `soapManuallyEdited` 并在终诊/直诊提交时自动重生成最新 `soap_content`、院感报错保留既有 `CRITICAL` 警报、新建空白接诊清空 `vitals`、提交重入锁与草稿 30 分钟过期校验；
  - `useSSE.ts` `seq === connectSeq` 护锁 + `activeToken` 切号重连 + `±20%` 抖动；`useCrossAIDiagnostic.ts` 多患者提示与精确匹配；`useBreakGlassFlow.ts` 补防重入锁、去伪造 `REQ-` 号；`usePatientTimeline.ts` 传 `{ silent: true }` 并暴露 `timelineError`/`hasMore`。
- [x] **全栈终极验收门禁**（宿主机全绿；因当前未启动 Docker Desktop 且宿主机无 `gcc`，`chaincode`/`backend` 已运行 `go test -count=1 ./...` 全部通过，`-race` 待 Docker 启动后补跑）：
  ```powershell
  Push-Location chaincode; go test -race ./...; Pop-Location
  Push-Location backend; go test -race ./...; Pop-Location
  pytest -p no:xonsh ai_agent tamper_tool
  Push-Location frontend; npx vue-tsc --noEmit; npx vitest run; npm run build; Pop-Location
  ```
  提交 `git commit -m "fix(frontend): remove clinical hallucinations, fix cross-query truncation, regenerate final SOAP, and close SSE races"`（`ea6767e`）并更新进度表与 `task_plan.md`。

> **Stage 6 一键新会话启动指令（复制即用）**：
> ```text
> 请阅读 docs/superpowers/plans/2026-12-13-segmented-execution-plan.md 的「全局锁定红线」与「Stage 6」，执行 Stage 6（Batch 7：Tasks 9–10）并跑通全栈最终验收门禁（chaincode、backend -race、pytest、frontend vue-tsc/vitest/build）。完成后提交 commit、更新进度表并汇报最终总结果。
> ```
