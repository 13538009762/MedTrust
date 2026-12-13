# MedTrust 核心算法与全栈模块深度审计及优化实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 修复在完成前期基础治理（Batch 1–3）后，深度代码扫描新发现的 **24 项核心算法逻辑缺陷、安全绕过漏洞、状态机脑裂与高复杂度瓶颈**，实现密码学存证、零信任风控、临床自然语言识别与受控 AI 护栏的生产级闭环。

**Architecture:** 严格保持现有 88 条 RESTful/SSE 路由契约与 JSON 字段结构零破坏（向后兼容 v1 链上资产与存量密文），通过「链码与双哈希全字段验真加固（Batch 4）→ 零信任策略统一与风控分片加速（Batch 5）→ 临床否定语义双端同构与 AI 纵深护栏（Batch 6）→ 前端临床去幻觉与工作流原子同步（Batch 7）」四个批次共 10 个独立可测任务渐进落地。

**Tech Stack:** Go 1.26 (Gin, GORM, AES-256-GCM, Hyperledger Fabric Contract API 2.5, Kubo IPFS), Python 3.12 (FastAPI, Pydantic v2, `httpx.AsyncClient`), Vue 3 + TypeScript + Pinia + Vitest.

**Spec:** `docs/ARCHITECTURE_AND_CODE_MAPPING.md` 与 `task_plan.md`

---

## Global Constraints

- **路由与字段零破坏契约**：严禁修改任何既有公开路由路径，必须保持 `tests/golden/routes.txt` 黄金路由测试 100% 通过；严禁修改既有 Go `snake_case` JSON 序列化标签，严禁为既有 `uint64` ID 字段添加 `,string`。
- **存量账本与密文向下兼容**：新版 `clinicalHashPayload`（v2 扩展归属字段）与信封加密 DEK AAD 绑定在验真/解密侧必须保留对存量 v1 种子资产（`REC20250501001` 等）的无损兼容判定，但禁止被置空 `EncryptedDEK` 的记录静默降级至空 `RecordNo` 弱派生密钥。
- **全栈门禁闭环**：每个任务遵循 TDD 红绿重构；每批次结束必须通过 `go test -race ./...`（含 `chaincode`）、`pytest -p no:xonsh`（`ai_agent` 与 `tamper_tool`）、以及前端 `npx vue-tsc --noEmit`、`npx vitest run`、`npm run build`。

## Review Focus

1. **存量 v1 链上种子病历兼容性**：升级 `ClinicalHash` 与 `sealedDEK` AAD 后，`REC20250501001`～`003` 及既有已上链档案在未重置 Fabric 卷时不得误报 `IsTampered = true`（归属 Task 2 & Task 4 单测覆盖）。
2. **复合否定与阳性并存的混合病历句子**：如 `"否认高血压、糖尿病、乙肝及HIV接触史，但3年前确诊活动性肺结核；青霉素不过敏 既往TPPA阳性"`，必须精准剥离否定列表且绝不漏报后半句的肺结核与梅毒（归属 Task 7 双端黄金语料单测覆盖）。
3. **跨院单病历多子资源并发加载不触发自锁**：医生打开 1 份已授权跨院病历（并发触发病历详情 + 院感评估 + 2 张影像预览 + 链上验真共 5 个接口）时，`RULE-F1` 同患者频次计数仅记为 1 次就诊调阅，不得中途触发 `403 PENDING_CONFIRM`（归属 Task 6 单测覆盖）。
4. **Fabric 背书成功但 MySQL 瞬时超时后的幂等自愈**：模拟 `CommitAsset` 已落块但本地事务报错或超时场景，严禁删除已上链 IPFS `cid`，且后台补偿重试遇到链码 `"已存在于账本中"` 时必须校验链上指纹并自动回填 `SyncStatus = COMPLETED`（归属 Task 2 & Task 3 单测覆盖）。
5. **非诊疗合规护栏对外部大模型自由文本字段的全覆盖**：当授权病历正文夹带 `</authorized_clinical_record>` 闭合标签与零宽字符越狱指令时，外部 LLM 返回的 `soap_summary.plan` 或 `treatment_plan_text` 若出现新开具处方剂量，必须被 Go 与 Python 双端后置护栏拦截净化（归属 Task 8 单测覆盖）。

---

## 一、 核心算法与模块扫描发现清单（共 24 项：9 Critical / 11 High / 4 Medium & Opt）

- **区块链三阶段验真与 IPFS（Batch 4）**：
  - `ALG-BC-01 [Critical]` `chaincode/medical_contract.go:14-74, 295-450`：`isAuthorizedEmergencyAuditor` 证书缺失 `role` 属性时 Fail-Open 且放行普通医院 `Org1MSP` 自批破窗；`RevokeAuthorizationRecord` 未校验组织归属与终态幂等；`deterministicTimestamp` 盲信客户端传入时间。
  - `ALG-BC-02 [Critical]` `medical_upload_service.go:262-282`、`medical_verify_service.go:102-135`、`verification_service.go:99-122`：`clinicalHashPayload` 遗漏 `PatientID/DoctorID/HospitalID/Title/ExamDoctor/ExamTime/CreatedAt` 且验真未比对链上归属字段；阶段三仅查本地 MySQL `FabricTxID/BlockHeight` 且 `Verified` 忽略 `stage3Pass`。
  - `ALG-BC-03 [Critical]` `medical_upload_service.go:369-408`、`medical_verify_service.go:156-258`、`medical_controller.go:352-363`：追加伪造归档附件可劫持 `SelectPrimaryMedicalFile` 且因回退匹配旧附件绕过三阶段验真；医技附件未纳入链上锚定；`serveRecordAttestationPDF` 误取 `rec.Files[0]`。
  - `ALG-BC-04 [Critical]` `medical_upload_service.go:162-188`、`encounter_service.go:655-708`、`pdf_generator.go:283`：Fabric 上链成功后若 MySQL 落库失败，`defer` 删除已上链 IPFS `cid` 且 PDF 含 `time.Now()` 不可重现，重试被链码判重永久锁死就诊单。
  - `ALG-BC-05 [Critical]` `pkg/ipfs/client.go:136-177, 222-250`：`KuboLiveClient.Cat` 本地磁盘缓存短路真实节点验真；Kubo 超时降级生成非法非 Base58 伪 `"Qm"+hex` CID 永久写入 Fabric。
  - `ALG-BC-06 [High]` `consistency_service.go:146-305`、`chain_compensation.go:75-171`、`cleanup_service.go:89-93`、`medical_contract.go:553-649`：空科室先算哈希后由 GORM 填 `综合门诊` 致假篡改；补偿队列误设链码创建幂等致死信、单 Tick 双重试且无退避；链码审计查询空结果退化全扫及游标后置过滤失效。
- **零信任多因子风控、ABAC 与破窗（Batch 5）**：
  - `ALG-ZT-01 [Critical]` `access_policy_service.go:175-259`、`auth_policy_repo.go:347-415`、`medical_query_service.go:275-358`：全局 `ALL_DOCTORS` 在引擎中按时间戳覆盖单病历 `PRIVATE` 锁但患者 UI 仍显示“私密受控”；单病历特定医生授权误撤销 `PRIVATE` 锁锚点致同院暴露。
  - `ALG-ZT-02 [Critical]` `medical_query_service.go:393-467`、`access_engine.go:408-438`、`middleware/rbac.go:9-34`：`GetRecords` 中 `DepartmentID==0` 直通、`"综合门诊"` 全院通配、`MEDIUM` 风险未脱敏泄露临床全文；后端缺失 `tech_*` 医技人员临床与破窗隔离守卫。
  - `ALG-ZT-03 [Critical]` `emergency_repo.go:178-188`、`emergency_service.go:135-281, 337-372`：患者提交 `OBJECTED` 异议后重置 1 小时冷却查询允许医生 1 秒后无限循环重破窗；异议未校验枚举且未向链上提交 `REVOKE_AUTH`；初筛 `isCritical` 分支为死代码。
  - `ALG-ZT-04 [High]` `pkg/risk/risk_engine.go:151-335`、`audit_repo.go:361-387`、`auth_policy_repo.go:61-74`：单次看病历触发 4 次子资源 `ACCESS_EVALUATE` 误触发 `RULE-F1` 自锁；DB 历史查询无错误返回 Fail-Open；全表拉取 `ALL_DOCTORS` 呈 $O(R \times A_{\text{global}})$ 扫描。
  - `ALG-ZT-05 [High]` `access_request_service.go:95-360`、`key_unlock_service.go:37-223`：申请允许 `RESTRICTED` 医生、伪造 `RiskScore:15`、`RecordID>0`+`ALL` 越权升级、审批无过期校验与 CAS；密钥解锁并发绕过 5 次上限、全局 `pat:<id>` 锁可远程 DoS 患者、解锁无患者 SSE 告警与 `HIGH` 风控阻断。
- **密码学信封加密与认证缓存（Batch 4 Task 4）**：
  - `ALG-CR-01 [High]` `pkg/crypto/aes_gcm.go:224-320`、`medical_upload_service.go:346-365`：`sealedDEK` 无 AAD 绑定、`RewrapDEK` 未校验 DEK 长度、置空 `EncryptedDEK` 可降级至空 `recordNo=""` 静态密钥。
  - `ALG-CR-02 [High]` `tools/rekey/main.go:40-126`、`config/config.go:88-171`：非原子无版本密钥轮转致脑裂及预览永久误标 `"TAMPERED"`；非生产 Fabric 模式弱密钥 `'!'` 填充绕过。
  - `ALG-CR-03 [High]` `pkg/captcha/captcha.go:137-155`、`auth_service.go:253-259, 533-645`、`user_repo.go:427-440`、`middleware/jwt.go:103-194`：SVG `<text>` 明文零 OCR 提取；改密/改医疗密钥无限流锁定、`MustChangePwd` 同密码绕过、>72 字节 Bcrypt 未拦截；`LockedUntil` 期满未清零旧计数致每 15 分钟 1 次请求永久锁号 DoS；Ticket 绕过改密吊销、封号不断 SSE。
  - `ALG-CR-04 [High]` `file_validator.go:35-84`、`medical_controller.go:828-838`、`memory_cache.go:102-125`、`ratelimit.go:111-135`：未拦截含 `/JavaScript` 活动 PDF 且内联缺 `CSP: sandbox`；共享 `DefaultCache` 刷 Ticket 驱逐黑名单与锁定记录；限流器淘汰最早桶重置攻击者计数。
- **院感否定语义引擎、AI Agent 与前端临床算法（Batch 6 & Batch 7）**：
  - `ALG-INF-01 [Critical]` `ai_diagnostic_service.go:839-880`：并列否定截断前 8 字致 `"否认乙肝、肺结核、梅毒及HIV感染史"` 残留 `"HIV感染史"` 误报 CRITICAL 艾滋病；`IndexAny(sub, "但曾")` 将 `"未曾感染HIV"` 反转为 `"曾感染HIV"`。
  - `ALG-INF-02 [High]` `infection_service.go:291-315, 490-565`：误扫待检项目名 `ExamItems`、疫苗/保护性抗体误报、全角 `（-）` 失效、`"HIV(-) HBsAg(+)"` 后缀交叉污染、`Contains("不过敏")` 整句丢弃漏报 HIV、肺结核脱敏预警遗漏 N95。
  - `ALG-INF-03 [High]` `frontend/src/utils/infectionGuard.ts`、`emergencyPatientUtils.ts`：前端缺失子句否定剥离致 `"无慢性乙肝"` 等全面误报，且将 `DEIDENTIFIED` 三级防护降级显示为二级防护。
  - `ALG-AI-01 [Critical]` `ai_diagnostic_service.go:883-933, 1005-1025`、`ai_agent/agent.py:25-40, 338-420`：`</authorized_clinical_record>` 标签逃逸与零宽字符绕过、`SoapSummary` 未过非诊疗处方护栏、`_format_llm_tool_result` 先 `[:1500]` 截断再脱敏致边界身份证/手机号泄露。
  - `ALG-AI-02 [High]` `ai_diagnostic_service.go:68-111, 201-300, 582-800`：0 授权患者 PII 枚举与不计入风控频次批量爬取；既往常规头孢处方误报过敏；矛盾检测漏读 `Diagnosis`/`req`；正常化验误标 `ABNORMAL`。
  - `ALG-AI-03 [Medium]` `ai_agent/{main.py,tools.py}`、`tamper_tool/{server.py,tamper_cli.py}`：无 `exp` JWT 放行、限流字典无界增长、靶场缺 `Host` 防 DNS Rebinding 校验及 `tamper_cli.py` `OR id=1` 误伤多行。
  - `ALG-FE-01 [Critical]` `useCrossRecordQuery.ts:151-245`：`authorized` 标签漏传 `only_cross_accessed: true` 被后端 `LIMIT 100` 截断丢失已授权病历，`catch` 缺请求序号守卫。
  - `ALG-FE-02 [High]` `useEncounterWorkflow.ts:226-247, 386-603`：打开终诊弹窗预生成陈旧占位 `soap_content` 未在提交时重生成即加密上链；院感接口报错抹除已有 `CRITICAL` 警报；新建接诊残留上一患者 `vitals`。
  - `ALG-FE-03 [High]` `medicalReportParser.ts`、`recordFormatters.ts`、`vitalSignsEvaluator.ts`、`useSSE.ts`：含“炎”字疾病凭空编造细菌感染白细胞升高幻觉；先 HTML 转义再高亮破坏 `&gt;`；`vitamin` 触发急性心梗预警；`SpO2 980%` 判正常、`BP 165/55` 误判低血压；`useSSE` 连接锁竞态。

---

## 二、 任务执行清单 (Tasks 1 – 10)

### Task 1: Hyperledger Fabric 链码监管鉴权 Fail-Closed、跨组织撤销隔离与审计分页索引优化
- **Files:** Modify `chaincode/medical_contract.go:14-75, 295-353, 398-450, 552-649`; Test `chaincode/medical_contract_test.go`
- [ ] **Step 1:** 在 `chaincode/medical_contract_test.go` 编写失败单测（无 `role` 属性 `Org1MSP` 证书越权自批破窗被拒、跨 MSP 撤销被拒与重复撤销幂等、客户端伪造时间戳被 `TxTimestamp` 覆盖、单记录审计分页走复合索引且空日志不扫全表）。
- [ ] **Step 2:** 运行 `cd chaincode && go test -v ./...` 确认失败。
- [ ] **Step 3:** 在 `chaincode/medical_contract.go` 实现 Fail-Closed 角色校验、撤销 MSP 归属与终态保护、`GetTxTimestamp()` 权威时间戳及 `GetStateByPartialCompositeKeyWithPagination` 索引分页。
- [ ] **Step 4:** 运行 `cd chaincode && go test -race -v ./...` 确认 PASS。
- [ ] **Step 5:** Commit `fix(chaincode): enforce fail-closed auditor role, revocation ownership, tx timestamp, and indexed audit pagination`

### Task 2: 双哈希 v2 全归属字段锚定、多附件全量指纹核验、先落库后上链防死锁与确定性 PDF
- **Files:** Modify `backend/service/medical_upload_service.go`, `backend/service/medical_verify_service.go`, `backend/service/verification_service.go`, `backend/service/encounter_service.go`, `backend/pkg/pdf/pdf_generator.go`, `backend/controller/medical_controller.go`; Test `backend/service/verification_service_test.go`, `backend/pkg/pdf/pdf_generator_test.go`
- [ ] **Step 1:** 编写失败单测（篡改 `doctor_id`/`hospital_id` 必检出、删除或追加伪造第二附件必检出、存量 v1 种子病历兼容通过、Fabric 超时不删已落库 IPFS 密文、跨秒生成 PDF 哈希一致）。
- [ ] **Step 2:** 运行 `cd backend && go test -v ./service -run "TestVerify|TestTamper" && go test -v ./pkg/pdf/...` 确认失败。
- [ ] **Step 3:** 实现 `ComputeRecordHashV2`（含归属字段与全附件排序指纹）、链上归属核对、全附件解密验真、先落库 `SyncStatusPending` 后上链（禁止上链后 `defer` 删 IPFS）、确定性 `IssuedAt` PDF 生成及 `SelectPrimaryMedicalFile` 下载对齐。
- [ ] **Step 4:** 运行 `cd backend && go test -race -v ./service/... ./pkg/pdf/... ./controller/...` 确认 PASS。
- [ ] **Step 5:** Commit `fix(verification): bind ownership and all attachments in v2 clinical hash, prevent partial-failure IPFS deletion, and make PDF deterministic`

### Task 3: IPFS 验真直连核验、标准 CIDv1 确定性回退与一致性补偿幂等/退避治理
- **Files:** Modify `backend/pkg/ipfs/client.go`, `backend/pkg/blockchain/{ledger.go,gateway.go,fabric_gateway.go}`, `backend/service/{consistency_service.go,chain_compensation.go,cleanup_service.go}`, `backend/cmd/main.go`; Test `backend/pkg/ipfs/client_test.go`, `backend/service/consistency_service_test.go`, `backend/pkg/blockchain/blockchain_test.go`
- [ ] **Step 1:** 编写失败单测（`CatVerified` 绕过本地脏缓存检测远程块损坏、`CreateRecordWithConsistency` 空科室落库不报假篡改、链码返回“已存在”时补偿任务 1 次幂等收敛为 `DONE`、指数退避与单 Tick 去重）。
- [ ] **Step 2:** 运行 `cd backend && go test -v ./pkg/ipfs/... ./pkg/blockchain/... ./service -run "TestConsistency|TestCompensation"` 确认失败。
- [ ] **Step 3:** 实现 `CatVerified`、CIDv1 (`bafkrei...`) 离线计算、MockLedger 1:1 前缀与判重对齐、落库前默认值统一、补偿读回幂等与指数退避及 `cmd/main.go` 启动顺序收敛。
- [ ] **Step 4:** 运行 `cd backend && go test -race -v ./pkg/ipfs/... ./pkg/blockchain/... ./service/...` 确认 PASS。
- [ ] **Step 5:** Commit `fix(storage-sync): verify live IPFS blocks, align MockLedger with Fabric semantics, and add idempotent backoff compensation`

### Task 4: 信封加密 DEK AAD 绑定、平滑双密钥轮转、矢量路径验证码与认证/缓存隔离加固
- **Files:** Modify `backend/pkg/crypto/aes_gcm.go`, `backend/tools/rekey/main.go`, `backend/config/config.go`, `backend/pkg/captcha/captcha.go`, `backend/pkg/security/{password.go,file_validator.go}`, `backend/middleware/{jwt.go,ratelimit.go}`, `backend/repository/{memory_cache.go,redis.go,user_repo.go}`, `backend/service/auth_service.go`, `backend/controller/medical_controller.go`, `backend/router/router.go`; Test 对应测试包
- [ ] **Step 1:** 编写失败单测（跨病历替换 `v2:` `EncryptedDEK` 失败、验证码 SVG 无 `<text` 标签、锁定期满后错 1 次计数重置为 1、>72 字节与同密码改密拦截、含 `/JavaScript` PDF 被拒、刷 Ticket 不驱逐黑名单/锁定记录）。
- [ ] **Step 2:** 运行对应包 `go test` 确认失败。
- [ ] **Step 3:** 实现 `v2:<kek_id>:` DEK AAD 封装与 `AESPreviousMasterKey` 轮转兼容、移除空 `recordNo` 降级、Fabric 模式 32 字节强密钥校验、SVG 矢量 `<path>` 渲染、密码边界与锁号清零、Ticket 改密吊销与封号断 SSE、活动 PDF 拦截与 `CSP: sandbox`、分域 `MemoryCache` 与限流桶低计数优先淘汰。
- [ ] **Step 4:** 运行 `cd backend && go test -race -v ./config/... ./pkg/... ./middleware/... ./repository/... ./service/...` 确认 PASS。
- [ ] **Step 5:** Commit `fix(security-crypto): bind DEK AAD with key-id rollover, vectorize SVG captcha, fix lockout/revocation/cache isolation, and block active PDFs`

### Task 5: 隐私锁权威优先级统一、`GetRecords` 与 `AccessEngine` 严格对齐、`tech_*` 后端 RBAC 守卫与 $O(1)$ 授权索引
- **Files:** Modify `backend/model/authorization.go`, `backend/repository/auth_policy_repo.go`, `backend/service/{access_policy_service.go,access_engine.go,medical_query_service.go}`, `backend/middleware/rbac.go`, `backend/router/router.go`; Test `backend/service/access_matrix_test.go`, `backend/controller/security_audit_regression_test.go`, `backend/router/router_golden_test.go`
- [ ] **Step 1:** 编写失败单测（单病历 `PRIVATE` 优先于后续全局 `ALL_DOCTORS`、单点授权不破坏同院 `PRIVATE` 锁、`DepartmentID==0` 与 `"综合门诊"` 不通配放行、`MEDIUM` 风险在 `GetRecords` 脱敏、`tech_*` 访问破窗/初诊接口返回 403）。
- [ ] **Step 2:** 运行 `cd backend && go test -v ./service -run TestAccess && go test -v ./controller -run TestSecurity` 确认失败。
- [ ] **Step 3:** 实现统一隐私锁优先级、`GetRecords` 与 `AccessEngine` 判定收敛、`RejectTechnicianClinicalAccess` 中间件及按当前页患者集合构建 $O(1)$ 授权索引。
- [ ] **Step 4:** 运行 `cd backend && go test -race -v ./router/... ./service/... ./controller/...`（确保 `routes.txt` 黄金契约 100% 通过）。
- [ ] **Step 5:** Commit `fix(access-control): unify PRIVATE lock precedence, align GetRecords with AccessEngine, enforce backend tech RBAC, and index auth lookups`

### Task 6: 风控引擎子资源去重与按医生分片、破窗异议防重锁与链上撤销、申请/密钥解锁并发防护
- **Files:** Modify `backend/pkg/risk/risk_engine.go`, `backend/repository/{audit_repo.go,emergency_repo.go}`, `backend/service/{access_engine.go,emergency_service.go,access_request_service.go,key_unlock_service.go}`, `backend/controller/{emergency_access_controller.go,supervisor_controller.go}`; Test `backend/pkg/risk/risk_engine_test.go`, `backend/service/emergency_service_batch3_test.go`
- [ ] **Step 1:** 编写失败单测（30s 内同患者多子资源加载仅计 1 次调阅、患者 `OBJECTED` 后 24h 内禁止同医生重破窗且同步 `REVOKE_AUTH` 上链、非危重理由初筛报 `RULE_WARN_SUSPICIOUS`、并发密钥解锁严格 5 次锁定且不跨医生误锁患者）。
- [ ] **Step 2:** 运行 `cd backend && go test -v ./pkg/risk/... ./service -run "TestEmergency|TestRisk"` 确认失败。
- [ ] **Step 3:** 实现按医生分片风控窗口与 30s 就诊桶去重、DB 错误保守加分、破窗异议阻断锁与链上撤销、初筛逻辑修复、申请动态风险分与 CAS 审批、密钥解锁单医生分片锁与患者 SSE 告警。
- [ ] **Step 4:** 运行 `cd backend && go test -race -v ./pkg/risk/... ./service/... ./controller/...` 确认 PASS。
- [ ] **Step 5:** Commit `fix(zero-trust): deduplicate sub-resource risk hits, block post-objection break-glass loop, and harden consent/key-unlock state machines`

### Task 7: 临床中文否定语法解析重构与 Go / TypeScript 双端院感引擎同构对齐
- **Files:** Modify `backend/service/{ai_diagnostic_service.go,infection_service.go}`, `backend/controller/medical_controller.go`, `frontend/src/utils/{infectionGuard.ts,emergencyPatientUtils.ts}`; Test `backend/service/infection_service_test.go`, `frontend/src/utils/__tests__/{medicalUtils.spec.ts,emergencyPatientUtils.spec.ts}`
- [ ] **Step 1:** 在 Go 与前端 Vitest 同步写入 16 组黄金临床否定与混合语料单测（含长并列顿号否定、`"未曾感染HIV"`、全角 `（-）`、`"HIV(-) HBsAg(+)"`、`"青霉素不过敏 既往确诊HIV阳性"`、乙肝疫苗/表面抗体、待检 `ExamItems`、`DEIDENTIFIED` 三级 N95 防护映射）。
- [ ] **Step 2:** 运行双端单测确认失败。
- [ ] **Step 3:** 在 Go 与 TS 双端同构实现符号归一化、先分句后并列否定剥离、多字符转折词匹配、词素边界后缀截断、疫苗/家族史/待检单排除及三级全向防护提示。
- [ ] **Step 4:** 运行双端院感单测确认 100% 通过。
- [ ] **Step 5:** Commit `fix(infection-engine): rebuild Chinese clinical negation parser across Go and TS to eliminate HIV/HBV false alarms and false negatives`

### Task 8: AI 跨院诊断零授权阻断与风控联动、XML/Unicode 抗注入、全字段非诊疗护栏与靶场加固
- **Files:** Modify `backend/service/ai_diagnostic_service.go`, `backend/repository/audit_repo.go`, `ai_agent/{agent.py,tools.py,main.py}`, `tamper_tool/{server.py,tamper_cli.py}`; Test `backend/service/ai_diagnostic_service_test.go`, `ai_agent/{test_ai_boundary.py,test_agent.py}`, `tamper_tool/test_server.py`
- [ ] **Step 1:** 编写失败单测（0 授权调用 AI 诊断返回 403、病历内嵌 `</authorized_clinical_record>` 与零宽字符越狱被拦截、1500 字符截断边界处身份证仍脱敏、既往常规抗生素处方不报过敏、靶场非法 `Host` 头返回 403）。
- [ ] **Step 2:** 运行 Go AI 单测与 `pytest -p no:xonsh ai_agent tamper_tool` 确认失败。
- [ ] **Step 3:** 实现零授权 403 与风控频次计入、XML 标签转义与 NFKC/零宽清洗、`SoapSummary` 全字段非诊疗后置护栏、先全量脱敏后截断、LRU 限流与 `weakref` loop 管理及靶场 Host/快照加固。
- [ ] **Step 4:** 运行 Go 与 Python 全量测试确认 PASS。
- [ ] **Step 5:** Commit `fix(ai-safety): close cross-service indirect prompt injection, pre-truncation PII leak, zero-auth AI IDOR, and clinical contradiction bugs`

### Task 9: 消除前端临床解析与格式化幻觉、HTML 实体破坏及生命体征反常判定
- **Files:** Modify `frontend/src/utils/{medicalReportParser.ts,recordFormatters.ts,vitalSignsEvaluator.ts,passwordPolicy.ts,secureFileUrl.ts,timelineFormatters.ts,patientSearchUtils.ts,clinicalTemplates.ts}`; Test `frontend/src/utils/__tests__/*.spec.ts`
- [ ] **Step 1:** 在 7 个前端工具单测文件补充失败用例（`GGT` 高亮不破坏 `&gt;`、`vitamin` 不报心梗、乙肝/胃炎不伪造细菌白细胞升高幻觉、短证件号打码、`SpO2 980%` 报待核对、`BP 165/55` 不报低血压）。
- [ ] **Step 2:** 运行 `cd frontend && npx vitest run src/utils/__tests__/` 确认失败。
- [ ] **Step 3:** 修复原文分段安全高亮、词边界与否定过滤、移除 `getDisplayEtiology` 细菌感染幻觉、短证件号掩码、生命体征生理边界与脉压差判定、72 字节密码上限及 Safari 时间解析。
- [ ] **Step 4:** 运行 `cd frontend && npx vitest run src/utils/__tests__/ && npx vue-tsc --noEmit` 确认 PASS。
- [ ] **Step 5:** Commit `fix(frontend-clinical-utils): remove hallucinated bacterial etiology, fix HTML entity highlighting, and enforce physiological vital bounds`

### Task 10: 修复跨院查询 `LIMIT 100` 授权丢失、终诊 SOAP 实时重生成上链与 SSE 连接锁竞态
- **Files:** Modify `frontend/src/composables/{useCrossRecordQuery.ts,useEncounterWorkflow.ts,useSSE.ts,useCrossAIDiagnostic.ts,useBreakGlassFlow.ts,usePatientTimeline.ts}`; Test `frontend/src/composables/__tests__/{useCrossRecordQuery.spec.ts,useEncounterWorkflow.spec.ts,useSSE.spec.ts}`
- [ ] **Step 1:** 编写失败单测（`authorized` 标签必传 `only_cross_accessed: true`、终诊修改诊断/处方后提交的 `soap_content` 实时更新、院感网络报错不抹除已有 `CRITICAL` 警报、新建接诊清空 `vitals`、SSE 切号重连与 `isConnecting` 竞态保护）。
- [ ] **Step 2:** 运行 `cd frontend && npx vitest run src/composables/__tests__/` 确认失败。
- [ ] **Step 3:** 实现 6 个 Composable 的参数下推、终诊提交实时重生成 SOAP、状态重置、重入锁与竞态守卫。
- [ ] **Step 4:** 运行全栈闭环门禁（`chaincode` + `backend` `-race` + `pytest -p no:xonsh` + 前端 `vue-tsc` / `vitest` / `npm run build`）确认 100% 通过。
- [ ] **Step 5:** Commit `fix(frontend-workflows): pass only_cross_accessed filter, regenerate final SOAP before chain archiving, and close SSE/encounter state races`
