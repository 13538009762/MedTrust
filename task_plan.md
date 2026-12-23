# MedTrust 全栈审计修复执行计划 (Batch 1 → Batch 2 → Batch 3)

## 目标与约束
- **零破坏性契约（Non-Breaking）**：不修改既有公开路由路径（保持 `tests/golden/routes.txt` 100% 通过），不修改既有 Go `snake_case` JSON 字段名，不给 `uint64` ID 加 `,string`。
- **闭环验证**：每个 Batch 完成后必须全量运行 Go、Python (`-p no:xonsh`)、Frontend (`vitest` / `vue-tsc` / `build`) 验收门禁并通过。

## 阶段追踪

### Phase 0: 计划初始化
- **Status:** complete
- 创建持久化追踪计划文件 `task_plan.md`。

### Batch 1: P0 安全、鉴权、并发锁与临床正确性止血
- **Status:** complete
- **1A. Go 后端 P0**:
  - [x] G-P0-1: 消除 `RiskEngine.Evaluate` 持全局锁执行 4 次同步 MySQL 查询 + `GetRecords` 循环风控缓存 + `SetClock` 加锁 + `accessWindow` 上限保护
  - [x] G-P0-2: 修复 `FindRecentActiveEvent` 遗漏 `patient_feedback != 'OBJECTED'` + `SubmitPatientFeedback` 事务原子性
  - [x] G-P0-3: 修复 `exam-orders` 角色权限隔离、`HospitalID == 0` 绕过、已归档上链病历禁改写及 `CompleteExamOrder`/`ProcessExamOrder` 事务/条件更新
  - [x] G-P0-4: 修复 `serviceCtx(c)` 裸 `*gin.Context` 逃逸与取消信号吞没
  - [x] G-P0-5: 修复 `consistency_service` 手动事务、`medical_upload_service` IPFS `defer Delete` 前移、`access_policy_service` 事务与错误返回、`key_unlock_service`/`access_request_service` 吞错
  - [x] G-P0-7: 修复 `gorm.ErrRecordNotFound` Fail-Open 绕过（`access_engine`、`jwt.go`、`ai_diagnostic_service`、`encounter_service`、`key_unlock_service`、`medical_query_service`、`chain_compensation`）
  - [x] X-P0-1 (Go): `jwt.go` Ticket 白名单支持 `/medical-records/:id/download` + `DownloadMedicalFile` 取消 302 重定向改为直接流式输出 PDF
  - [x] 其余 Go P0: `GetByID` 对 `supervisor` 屏蔽 `PatientIDCard`/`PatientPhone`；`FabricGatewayService.GetBlockchainStatus` 脱敏且移除同步 TCP 探测；`cmd/main.go` 检查 `SetTrustedProxies`；`auth_service` 原子递增登录失败次数
- **1B. Python P0**:
  - [x] P-P0-1: `ai_agent/agent.py` 5 处 RBAC 空角色 Fail-Open 修复、Pydantic v2 Tool 入参校验、纯文本合规后置守卫、LLM `max_tokens`/超时/日志、`with ControlledMedicalTools` 释放 Session；`tools.py` 实现上下文管理与 `validate_record_id(bool)` 修复
  - [x] P-P0-2: `tamper_tool/server.py` `GET /api/records` 强制 `_require_tamper_token()`、前端带 Header、MySQL 超时与 `with cursor`、`LIMIT 200` 与去重、补充 `test_server.py` 回归测试
- **1C. Frontend P0**:
  - [x] V-P0-1: 修复 `useDoctorRecordActions`/`useRecordFileActions`/`useDoctorRecordList`/`useEncounterWorkflow` 跨患者传染病告警串扰竞态 + 浅拷贝行赋值
  - [x] V-P0-2: 修复 `usePrescriptionPresets` `'cardio_htn'` -> `'cardio'`；修复 `useCrossAIDiagnostic` 取消硬编码 `pid=1`/`张三`/`男/45`
  - [x] V-P0-3 & X-P0-1: 修复 `OverviewView` 桑基图 `escapeHtml` XSS；`auth.clearAuth()` 清理 `medtrust_encounter_draft` 并按医生 ID 隔离草稿；禁止 `AuthManagerView`/`PersonalView` 将明文 `medical_key` 写回 `sessionStorage`；延迟 `revokeObjectURL` 并补齐 `openImageModal`/`downloadImageFile` 错误处理

### Batch 2: P1 性能、稳定性、生命周期与泄漏治理
- **Status:** complete
- **2A. Go 后端与数据库 P1**:
  - [x] `user_repo` 全量补齐 `.Omit("avatar")` 与安全上限；`auth_policy_repo` 隐私锁按患者集合精准查询及列表上限；`AuditRepository.List` 上限封顶 200
  - [x] `SupervisorController.ListEmergencyEvents` 下推 SQL `patientID` 过滤并优化 O(N²) 统计为 O(N log N)
  - [x] `jwt.go` `isMustChangePassword` 多级缓存 + 改密失效；消除 `GetRecords`/`CompleteExamOrder`/`ValidateAuthorizedRecordScope` N+1
  - [x] `UserExistsByField` 字段白名单 + `escapeLikePattern`
  - [x] 幂等数据库复合索引迁移脚本 `database/migrations/20261201_add_composite_indexes_and_collation.sql` 与 `model/*.go` 索引对齐
  - [x] 后台 Goroutine `recover()` 与优雅停机排空（`audit_service`、`fabric_gateway`、`cleanup_service`、`memory_cache`、`ratelimit`）
  - [x] `NotificationController.Stream` 豁免 `WriteTimeout` 与统一 401 响应；`rbac.go` 安全断言；`sse/hub.go` 连接上限与 `-race` 修复；`ipfs/client.go` 原子落盘缓存与 `LimitReader`
- **2B. Python P1**:
  - [x] `ai_agent` 外部 LLM 有限次指数退避重试 + `session_verified` 避免单请求重复校验
- **2C. Frontend P1**:
  - [x] `AiDiagnosticDialog` `watch` 补 `{ immediate: true }`
  - [x] `OverviewView` 异步 `onMounted` `isUnmounted` 守卫与同步注册节流 `resize`
  - [x] `useSSE` 互斥防并发建连与登出二次校验 + `onScopeDispose`；`MainLayout` 路由 `watch` 节流
  - [x] `client.ts` 401 Token 比对防误杀、`ElMessage.error({ grouping: true })`、Blob 错误体解析；`composables` 与 `HospitalManagementView` 检查 `isErrorToastShown` 消除双弹窗；`ElMessageBox.alert` `.catch`；`submitAccessRequest` loading 锁
  - [x] `TreatmentPlanEditor` 缓存 `parsedPrescriptions` 与稳定 `:key`；`LabCenterView` 关窗清理 Blob URL；`PatientEmergencySearchView` 消除 `page_size: 15` 截断；`LoginView` 消除重复拉取验证码

### Batch 3: 跨栈可观测性、契约对齐、类型安全与工程卫生
- **Status:** complete
- **3A. 三端 `X-Request-ID` 透传、超时阶梯对齐与 FastAPI 统一异常信封**:
  - [x] Go `RequestIDMiddleware` + `cors.go` 放行与暴露头 + `DiagnosticAssist` 透传 `ctx`/`X-Source`/`ClientIP`/`X-Request-ID` + `config.go` DSN 警告 + `risk_engine` `Asia/Shanghai`
  - [x] Python `ai_agent` 中间件透传 `X-Request-ID` + CORS + `@app.exception_handler(HTTPException)` 统一信封 + `summarize_patient_soap` 超时 `(3.05, 35)`
  - [x] Frontend `client.ts` 生成 `X-Request-ID` + `api/ai.ts` 封装 `aiChatApi` + `AiAssistantDialog` 接入与动态 trace 标签 + `nginx.conf` CSP 与 `proxy_read_timeout 75s`
- **3B. 契约、类型、表单/弹窗脏状态、路由与时间工具对齐**:
  - [x] `api/auth.ts` `getMeApi` 路径修正与 `updateMedicalKeyApi` 类型收紧；移除死封装 `resetUserPasswordApi`
  - [x] `types/index.ts` 导出 `./clinical`；对齐 `types/{system,emergency,record,clinical}.ts` 与 Go 响应；收紧 `api/access.ts`/`api/system.ts`/`types/clinical.ts` 类型
  - [x] `recordFormatters.ts` 修复 `formatPatientName` 假姓名与 `formatTime` 时区转换（同步更新单测）；`timelineFormatters.ts` 按自然日零点算 `diffDays`
  - [x] `router/index.ts` 隔离 `tech_*` 临床路由 + `must_change_pwd` 强制改密拦截
  - [x] 删除死组件 `ExamOrderDispatchDrawer.vue`/`BreakGlassEmergencyDialog.vue`；修复 `PersonalView` 身份证校验与 `<el-form>` 校验；修复 `AuthManagerView`/`PatientEmergencySearchView`/`useBreakGlassFlow` 弹窗脏状态；修复 `CrossRecordResultTable` 等子组件直改 `props`；禁止 SVG 上传预览

### Batch 4 → Batch 7 (Stage 1–6): 核心算法加固与全栈优化闭环
- **Status:** complete (分支 `security/hardening`)
- **Stage 1 (Batch 4A, `ab37067`)**: 路线 A 真 Fabric CA 签发 `role=supervisor:ecert` + 链码 Fail-Closed 监管鉴权/撤销归属/账本时间/复合索引分页 + Go 双身份网关。
- **Stage 2 (Batch 4B, `bde17d2`)**: 双哈希 v2 全归属与多附件全验真（兼容 v1 存量种子病历）+ MySQL 同事务 Outbox 防删块 + 确定性 PDF + Kubo 直连核验与补偿幂等退避。
- **Stage 3 (Batch 4C, `9f1f0bc`)**: 信封 DEK `v2:<kek_id>` AAD 绑定与双密钥轮转 + 矢量路径 SVG 验证码 + 72 字节密码策略/锁号窗口归零/活动 PDF 沙箱拦截/安全缓存分域。
- **Stage 4 (Batch 5, `c92c023`)**: DD-02 科室协同三处收敛 + `SINGLE PRIVATE > ALL` 隐私锁优先级统一 + 后端 `tech_*` RBAC 守卫 + 风控按医生分片与 30s 子资源合并 + 破窗异议防重锁与链上撤销 + 密钥解锁防爆破。
- **Stage 5 (Batch 6, `a108036`)**: DD-03 16 组共享临床否定黄金语料 (`tests/golden/infection_negation_cases.json`) Go/TS 双端同构对齐 + 统一 `DEIDENTIFIED` 防护文案 + AI 零授权 403/XML 抗注入/三层非诊疗护栏 + 靶场 DNS Rebinding 防护。
- **Stage 6 (Batch 7, `ea6767e`)**:
  - [x] Task 9: `medicalReportParser.ts` 原文分段高亮与 `\bami\b`/否定过滤/多行结论与 EMR 标题防误解析；`recordFormatters.ts` 去细菌白细胞幻觉与短证件号脱敏/`formatFileSize(0)`/`formatPatientName`；`vitalSignsEvaluator.ts` 生理极值与单纯收缩期高血压；`passwordPolicy.ts`/`secureFileUrl.ts`/`timelineFormatters.ts`/`patientSearchUtils.ts`/`clinicalTemplates.ts`。
  - [x] Task 10: `useCrossRecordQuery.ts` `only_cross_accessed: true` + `catch` 竞态护卫 + 合并路由 `watch` + `symptoms` 缓存键；`useEncounterWorkflow.ts` `soapManuallyEdited` 与提交实时重生成 SOAP + 保留既有高危院感警报 + 空白接诊清 `vitals` + 防重入与 30 分钟草稿过期；`useSSE.ts`/`useCrossAIDiagnostic.ts`/`useBreakGlassFlow.ts`/`usePatientTimeline.ts`。

## Next Step
全部 Batch 1 → Batch 7（Stages 1–6）已完成并在宿主机通过全栈验收门禁：
- `chaincode`: `go test -count=1 -v ./...` 4/4 PASS
- `backend`: `go test -count=1 ./...` 15/15 包全绿（含 88 条黄金路由测试）
- `ai_agent` + `tamper_tool`: `pytest -p no:xonsh -v ai_agent tamper_tool` 47/47 PASS
- `frontend`: `npx vue-tsc --noEmit` 0 errors / `npx vitest run` 17 文件 85 passed / `npm run build` 构建成功
- 待办项：宿主机未安装 `gcc` 且当前未启动 Docker Desktop，启动 Docker Desktop 后可在 Linux Go 容器内一键补跑 `chaincode` 与 `backend` 的 `go test -race ./...` 最终竞态扫描。

### Batch 8: 方案 B 实名变更审批工单流与医生/执业人员离职注销闭环
- **Status:** in_progress
- [x] 数据模型与迁移：`model/user.go` 扩展离职归档字段；新建 `model/account_change_request.go` 与 `database/migrations/20261222_add_account_governance.sql`；`repository/db.go` 注册 `AutoMigrate`。
- [x] 后端仓库与服务：新建 `repository/account_change_repo.go`、`service/account_governance_service.go`；`service/auth_service.go` 锁定受控角色（`doctor`/`technician`/`supervisor`）直改姓名与身份证并区分离职注销登录拦截提示。
- [x] 控制器、路由与通知：新建 `controller/account_governance_controller.go`；更新 `system_controller.go`（拦截已离职账号恢复/改资料/重置密码/解锁）、`notification_controller.go`（管理员待审工单与申请人审批结果通知）、`router/router.go` 与 `tests/golden/routes.txt`。
- [x] 前端闭环：更新 `types/user.ts`、`api/auth.ts`、`api/system.ts`、`PersonalView.vue`（锁定字段+工单提交/撤回列表）、新建 `views/admin/AccountApprovalView.vue`（管理员审批台）、更新 `router/index.ts`、`MainLayout.vue` 与 `UserManagementView.vue`（离职注销入口与归档状态展示）。
- [ ] 全栈验证：后端编译、黄金路由、`TestAccountGovernance` 集成测试、前端 `vue-tsc` + `npm run build` 及本地 MySQL 表结构核验。
