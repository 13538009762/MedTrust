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

## Next Step
全部 Batch 1 → Batch 2 → Batch 3 已完成并通过全栈最终验收门禁（Go 12 个测试包全部 `ok`，`ai_agent` 26 passed，`tamper_tool` 4 passed，Frontend `vue-tsc --noEmit` 0 errors / Vitest 14 文件 56 passed / `npm run build` 构建成功）。
