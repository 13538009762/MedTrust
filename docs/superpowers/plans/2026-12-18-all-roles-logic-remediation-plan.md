# MedTrust 2.0 全用户视角逻辑修复总路线图与 P0 详细实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 按“全局总路线图 + 分阶段滚动细化”模式，系统性根治全栈审计确认的 56 项跨角色逻辑、隐私越权、临床安全、状态机竞态与运维死路缺陷，并落地五角色模型（`doctor / technician / patient / supervisor / admin`）。

**Architecture:** 采用“安全与隐私止血（P0）→ 全角色主业务闭环（P1）→ 审计/链码/数据保真打磨（P2）”三阶段推进。P0 先完成 `role = 'technician'` 数据库无损迁移、Fail-Closed 五角色鉴权、单份隐私策略覆盖全局策略与并发/急诊/会话防锁死；P0 全绿门禁后再基于最新代码滚动细化 P1 文件级计划，P1 全绿后再滚动细化 P2。

**Tech Stack:** Go 1.22+ (Gin / GORM / JWT / Hyperledger Fabric Gateway) · Vue 3 + TypeScript + Pinia + Element Plus · Python 3.10+ (FastAPI AI Agent / Pytest) · Hyperledger Fabric Go Chaincode · MySQL 8.0 · Redis · IPFS Kubo

**Spec:** [all_roles_logic_audit_report.md](file:///C:/Users/JasonHe/.gemini/antigravity/brain/cb8a83f9-3096-4bdd-82e2-a58165555259/all_roles_logic_audit_report.md) + 用户拍板的 4 项核心架构与流程决策（2026-12-18）。

---

## Global Constraints（全局执行红线 — 所有批次强制遵守）

1. **种子病历验真绿灯 & 演示登录零阻断**：预置种子病历 `REC20250501001`、`REC20250501002`、`REC20250501003` 的链上防篡改核验必须保持绿灯；全部预置演示账号使用默认口令 `123456` 登录不受阻断（`tech_*` 账号迁移为 `role = 'technician'` 后仍可使用 `123456` 正常登录进入 `/doctor/lab-center`）。
2. **严禁借机拆解巨石 `.vue` 组件**：对 `DoctorRecordsView.vue`、`PatientEmergencySearchView.vue`、`AuthManagerView.vue`、`PatientRecordsView.vue`、`PersonalView.vue`、`UserManagementView.vue`、`MainLayout.vue` 等现有大型单文件组件仅做精准最小修改，严禁借修复名义重构拆分组件树。
3. **停用医院治理边界（P1 `ADM-04`）**：医院设为 `status = 0` 时，仅拦截临床写操作、医技接单/回传与病历调阅，**不全局禁止该院用户登录系统**（保留查看个人中心与停用提示能力）。
4. **小批次闭环门禁**：每完成一个小批次立即全量执行对应模块验收门禁（Go / Chaincode / Python `-p no:xonsh` / Frontend `vue-tsc` + `vitest` + `build`），汇报结果经人工确认后再推进下一批。
5. **数据库迁移安全**：所有库表/数据变更通过幂等迁移 SQL 落在 `database/migrations/`，严禁手工执行破坏性 DDL。

## Review Focus（高危边界与隐性失效点 — 已逐项绑定到对应任务测试）

1. **旧 `tech_*` 令牌与迁移平滑性**：数据库迁移后旧 `tech_*` 账号 `role` 已变为 `technician`，若仍有人持有迁移前签发的 `role="doctor"` 旧 JWT 访问临床接口或附件接口，必须因 `AccessEngine` 校验 `req.Role != user.Role`（[access_engine.go:301](file:///e:/EnglishEncoding/competition/last/MedTrust/backend/service/access_engine.go#L301)）与中间件核验被 Fail-Closed 拒绝（绑定 Task 1.2 测试）。
2. **单份策略 vs 增补型同意（避免误杀全局医院授权）**：当患者拥有全局 `HOSPITAL 1` 授权、且外院医生 B 通过 `ApproveRequest` 获单份同意（或破窗 `AUTH_EMG*`）时，绝不能反向锁死医院 1 的全局权限；只有显式通过 `SetRecordAccessPolicy(DOCTOR/HOSPITAL/PRIVATE)` 设置排他策略时才锚定 `SINGLE PRIVATE` 基线屏蔽全局 `ALL`（绑定 Task 1.5 测试）。
3. **单份白名单被患者撤销后的回落态**：患者对病历 R1 设为“仅限医生 A”，随后在授权页撤销医生 A 的 `SINGLE DOCTOR` 授权时，因排他 `SINGLE PRIVATE` 基线仍在，R1 必须安全回落为 `PRIVATE`（私密受控），绝不静默暴露回全局 `ALL_DOCTORS`（绑定 Task 1.5 测试）。
4. **多检查单与终诊并发竞态下 IPFS 孤儿块回收**：并发调用 `CompleteEncounterFinal` 时，失败方（CAS 影响行数为 0）必须触发 `defer` 删除自己刚刚上传的孤儿 IPFS 块且**不得**删除胜出方已持久化的归档 PDF 块（绑定 Task 2.4 测试）。
5. **改密重签 Token 时序边界**：`ChangePasswordWithContext` 写入 `password_changed_at_ns = nowNs` 后立即签发新 JWT，新 JWT 的 `IssuedAtNano` 必须严格 `>= password_changed_at_ns`（避免同纳秒或时钟抖动导致刚签发的新 Token 立刻被 `issuedAtNs < pwdChangedNs` 判为 401，绑定 Task 3.1 测试）。

---

# 第一部分：P0 / P1 / P2 全量总览路线图（覆盖全部 56 项审计问题）

## 1.1 分阶段排期与 56 项全量覆盖表

| 阶段 | 小批次 | 主题目标 | 覆盖问题 ID（共 56 项，零遗漏） | 数量 | 核心依赖 / 前置条件 |
| :--- | :--- | :--- | :--- | :---: | :--- |
| **P0** | **P0-Batch 1** | 五角色拆分 (`technician`) 与患者隐私/IDOR 止血 | `TECH-01`、`TECH-02`、`TECH-04`、`PAT-01`、`PAT-02`、`PAT-03` | **6** | 无（首个落地批次，含 DB 幂等迁移） |
| **P0** | **P0-Batch 2** | 急救随访死锁、职业暴露预警、AI 篡改防护与诊疗并发锁 | `DOC-01`、`DOC-02`、`DOC-03`、`DOC-04`、`DOC-05` | **5** | 依赖 P0-B1（`technician` 角色与附件白名单稳定） |
| **P0** | **P0-Batch 3** | 改密会话无缝续期、`must_change_pwd` 闭环与建号/重置密码防锁死 | `G-01`、`ADM-01` | **2** | 依赖 P0-B1（`CreateUser` 已支持五角色；本批更新 `tests/golden/routes.txt` +1 条路由） |
| **P1** | **P1-Batch 1** | 医生本地诊疗、跨院联查、申请网关与急救检索全流程修通 | `DOC-06`、`DOC-07`、`DOC-08`、`DOC-09`、`DOC-10`、`DOC-11`、`DOC-12`、`DOC-13` | **8** | 依赖 P0 全绿（`DOC-01~05` 状态机与并发锁就位） |
| **P1** | **P1-Batch 2** | 患者策略/批解锁/审计入口 + 监管待审/重开状态机/复权与大屏修复 | `PAT-04`、`PAT-05`、`PAT-06`、`PAT-07`、`PAT-08`、`PAT-09`、`SUP-01`、`SUP-02`、`SUP-03`、`SUP-04`、`TECH-03` | **11** | 依赖 P0-B1/B2（`PAT-02/03`、`DOC-01`）；含 Chaincode 状态机升级 (`SUP-02`) |
| **P1** | **P1-Batch 3** | 停用踢出、用户信息同步、预设头像、切号清理与全局 AI 助手对齐 | `G-02`、`G-03`、`G-04`、`G-05`、`G-06`、`G-07` | **6** | 依赖 P0-B1/B3（`technician` 隔离 + `G-01` 会话策略） |
| **P1** | **P1-Batch 4** | 系统管理员建号隔离、编辑/解冻、停用医院业务拦截与路由修复 | `ADM-02`、`ADM-03`、`ADM-04`、`ADM-05` | **4** | 依赖 P0-B1/B3（`ADM-01` 重置密码与五角色校验） |
| **P2** | **P2-Batch 1** | 审计不可抵赖、防篡改与 `tamper_tool` v2、链码补偿契约与统计保真 | `SUP-05`、`SUP-06`、`SUP-07`、`SUP-08`、`SUP-09` | **5** | 依赖 P1-B2（监管工作台与链码状态机稳定） |
| **P2** | **P2-Batch 2** | 医生跨院/破窗文案与数据保真、医技领单与附件类型对齐 | `DOC-14`、`DOC-15`、`DOC-16`、`TECH-05` | **4** | 依赖 P1-B1（医生与医技核心链路稳定） |
| **P2** | **P2-Batch 3** | 通知中心持久化、调阅密钥/资料细节、管理员校验与种子/Schema 统一 | `PAT-10`、`G-08`、`G-09`、`ADM-06`、`ADM-07` | **5** | 依赖 P1-B3/B4（账号与会话治理稳定）；含种子与 Schema 对齐迁移 |
| **总计** | **10 个小批次** | **P0 (13) + P1 (29) + P2 (14)** | **全部 56 项问题 100% 覆盖** | **56** | 滚动细化：P0 全绿 -> 细化 P1 -> P1 全绿 -> 细化 P2 |

## 1.2 依赖关系 DAG

```mermaid
flowchart LR
    P0B1["P0-Batch 1<br>五角色拆分 + 隐私/IDOR"] --> P0B2["P0-Batch 2<br>破窗死锁 + 院感 + AI篡改 + 并发锁"]
    P0B1 --> P0B3["P0-Batch 3<br>改密续期 + 临时密码/重置路由"]
    P0B2 --> GATE0{{"P0 全绿门禁"}}
    P0B3 --> GATE0

    GATE0 --> P1B1["P1-Batch 1<br>医生本地/跨院/急救链路"]
    GATE0 --> P1B2["P1-Batch 2<br>患者策略 + 监管状态机/链码 + 医技检查单脱敏"]
    GATE0 --> P1B3["P1-Batch 3<br>停用踢出 + 头像 + 切号 + AI助手"]
    GATE0 --> P1B4["P1-Batch 4<br>管理员编辑/解锁 + 停用医院治理"]

    P1B1 --> GATE1{{"P1 全绿门禁"}}
    P1B2 --> GATE1
    P1B3 --> GATE1
    P1B4 --> GATE1

    GATE1 --> P2B1["P2-Batch 1<br>审计不可抵赖 + tamper_tool v2 + 补偿契约"]
    GATE1 --> P2B2["P2-Batch 2<br>医生/医技保真与领单"]
    GATE1 --> P2B3["P2-Batch 3<br>通知/密钥/种子与Schema统一"]
    P2B1 --> GATE2{{"P2 终验门禁"}}
    P2B2 --> GATE2
    P2B3 --> GATE2
```

## 1.3 数据库迁移、链码升级与黄金路由清单

| 阶段 | 变更类别 | 目标文件 | 内容与幂等/回滚要点 |
| :--- | :--- | :--- | :--- |
| **P0-B1** | DB 迁移 SQL | 新建 `database/migrations/20261218_split_technician_role.sql` | 经核验 `users.role` 已为 `VARCHAR(20)`（非 ENUM），无需改表结构；幂等 `UPDATE users SET role = 'technician' WHERE role = 'doctor' AND LOWER(TRIM(username)) LIKE 'tech\_%' ESCAPE '\\'`，附更新列注释与可逆回滚 SQL。 |
| **P0-B3** | 黄金路由 | `tests/golden/routes.txt`（88 → 89 条） | 挂载 `POST /api/v1/system/users/:id/reset-password`（仅限 `admin` + 限流），同步更新黄金路由文件。 |
| **P1-B2** | Fabric 链码 | `chaincode/medical_contract.go` | `UpdateEmergencyStatus` 新增受控重开规则：允许 `CLOSED_APPROVED -> UNDER_INVESTIGATION`（仅当 `reopen_by_patient_objection` / 异议重开条件成立），保持 `CLOSED_VIOLATION` 终态严格不可逆。 |
| **P1-B4** | 黄金路由 | `tests/golden/routes.txt` | 如新增 `PUT /api/v1/system/users/:id`（编辑用户信息）与 `POST /api/v1/system/users/:id/unlock`（人工解除登录锁），在细化 P1 时同步登记。 |
| **P2-B3** | DB 迁移 SQL | 规划 `database/migrations/202612xx_align_schema_and_seed_depts.sql` | 对齐 `audit_logs.result VARCHAR(32)`、`users.password_changed_at_ns`、`consistency_tasks.next_retry_at`、修复 4 名跨院错配科室医生与历史种子病历 `department_id`。 |

## 1.4 统一验收门禁标准（每个小批次结束必跑）

| 层级 | 验收命令（工作目录 `e:\EnglishEncoding\competition\last\MedTrust`） | 通过标准 |
| :--- | :--- | :--- |
| **Go Backend** | `Set-Location backend; go vet ./...; go test -count=1 ./...` | 0 vet 告警，全部测试包 100% PASS（含 `TestGoldenRoutes` & 新增回归测试） |
| **Chaincode** | `Set-Location chaincode; go test -count=1 -v ./...` | 全部链码单测 100% PASS |
| **Python AI & Tamper** | `pytest -p no:xonsh -v ai_agent tamper_tool` | 全部 Pytest 用例 100% PASS |
| **Frontend** | `Set-Location frontend; npx vue-tsc --noEmit; npx vitest run; npm run build` | 0 TS 错误，全部 Vitest PASS，Vite 生产构建成功 |
| **红线抽检** | 验证种子病历 `REC20250501001~003` 验真绿灯 & 演示账号 `123456` 登录可用 | 全绿无回归 |

---

# 第二部分：P0 文件级详细实施计划（立即可执行 — 3 个小批次，13 项问题）

## P0-Batch 1：五角色拆分（`technician`）与患者隐私 / IDOR 止血（6 项：`TECH-01` / `TECH-02` / `TECH-04` / `PAT-01` / `PAT-02` / `PAT-03`）

### Task 1.1：数据库幂等迁移脚本 + 种子与文档五角色同步（`TECH-02` / `TECH-04` 基础）

**Files:**
- Create: `database/migrations/20261218_split_technician_role.sql`
- Modify: `backend/model/user.go:14`
- Modify: `backend/repository/seed.go:91-120`
- Modify: `database/seed_db.py:36, 316-395`
- Modify: `deploy/mysql/init.sql:31987-31992`
- Modify: `ACCOUNTS.md:20, 60-72`

**Interfaces:**
- Produces: 五角色合法枚举值 `{"doctor", "technician", "patient", "supervisor", "admin"}`；全部 6 个预置医技账号（`tech_lab_a/b/c`, `tech_pacs_a/b/c`）的 DB `role` 为 `'technician'`。

- [ ] **Step 1: 创建幂等迁移脚本 `database/migrations/20261218_split_technician_role.sql`**
  - 核验 `users.role` 已为 `VARCHAR(20)`，不改列类型（避免大表锁），仅更新列注释为 `'角色: doctor, technician, patient, supervisor, admin'`，并执行幂等数据迁移：
    ```sql
    UPDATE users
    SET role = 'technician', updated_at = NOW()
    WHERE role = 'doctor' AND LOWER(TRIM(username)) LIKE 'tech\_%' ESCAPE '\\';
    ```
  - 文件末尾附带可逆回滚 SQL 注释块（仅应急回退用）。

- [ ] **Step 2: 更新 `backend/model/user.go` 与 `backend/repository/seed.go` 启动幂等同步**
  - `backend/model/user.go:14` 注释更新为 `// doctor, technician, patient, admin, supervisor`。
  - `backend/repository/seed.go` 新增非生产/开发库幂等迁移语句（放在 `SeedInitialData` 第 4 步之后）：将既有 `role = 'doctor' AND LOWER(TRIM(username)) LIKE 'tech\_%'` 的演示医技账号自动升级为 `role = 'technician'`（保留密码 `123456` 与状态），保证存量测试 DB 在执行 `go test` 或本地启动时自动过渡。

- [ ] **Step 3: 同步 `deploy/mysql/init.sql`、`database/seed_db.py` 与 `ACCOUNTS.md`**
  - `deploy/mysql/init.sql:31987-31992`：将 6 条 `tech_lab_*/tech_pacs_*` 记录的 `role` 从 `'doctor'` 改为 `'technician'`。
  - `database/seed_db.py:36` 更新列注释；在 `departments` 与 `users` 补齐 6 个医技账号（`role='technician'`），与 `init.sql` 保持一致。
  - `ACCOUNTS.md:62` 更新说明为“数据库中 `role` 为独立角色 `technician`，与临床医生 `doctor` 实现职责分离”。

---

### Task 1.2：后端五角色 Fail-Closed RBAC、检查单开放与技师附件最小白名单（`TECH-01` / `TECH-02`）

**Files:**
- Modify: `backend/middleware/rbac.go:1-55`
- Modify: `backend/router/router.go:51-145`
- Modify: `backend/service/access_engine.go:355-365`
- Modify: `backend/repository/exam_order_repo.go:100-145`
- Modify: `backend/controller/medical_controller.go:468-595, 730-785`
- Modify: `backend/controller/system_controller.go:238-286`
- Modify: `backend/controller/security_audit_regression_test.go:803-864`
- Test: `backend/controller/technician_rbac_regression_test.go` (Create)

**Interfaces:**
- Produces:
  - `ExamOrderRepository.HasTechnicianOwnedFile(technicianID, hospitalID, recordID uint64, ipfsCID string) (bool, error)`
  - `middleware.RequireRoles(...)` 全路由显式五角色矩阵（不再依赖 `tech_` 用户名黑名单拦截临床接口）
  - `SystemController.CreateUser` 支持 `role = "technician"`（业务编号前缀 `TEC`，校验 `hospital_id > 0` 且所属医院有效；若传 `department_id > 0` 校验科室存在且属于该医院）

- [ ] **Step 1: 编写失败回归测试 `backend/controller/technician_rbac_regression_test.go` 并更新 `security_audit_regression_test.go:803-864`**
  - 用例 1 `TestTechnicianRBAC_BlockedOnAllClinicalReadAndWriteRoutes`：创建 `role = "technician"` 账号（含不以 `tech_` 开头的新建技师如 `lab_wang_p0`），逐一断言以下全部接口返回 **403**：
    - 写/AI 路由：`POST /encounters/initial`、`POST /medical-records/upload`、`POST /encounters/:id/complete`、`POST /infection-risks/evaluate-text`、`POST /ai/diagnostic-assist`、`POST /access/requests`、`POST /access/requests/apply-consent`、`POST /access/batch-consent`、`POST /access/unlock-patient-key`、`POST /access/requests/unlock-by-key`、`POST /access/break-glass`、`POST /access/emergency-batch`。
    - 临床只读/核验路由（原 `TECH-02` 漏洞）：`GET /patients`、`GET /medical-records`、`GET /medical-records/1`、`GET /medical-records/1/download`、`GET /patients/4/infection-risks`、`GET /medical-records/1/infection-risks`、`GET /authorizations`、`GET /verification/1`、`POST /verification/1`、`GET /system/doctors`。
  - 用例 2 `TestTechnicianRBAC_StaleDoctorTokenRejectedByAccessEngine`：为已迁为 `role="technician"` 的用户构造旧 `role="doctor"` JWT，调用 `GET /medical-records/1` -> 断言 403（验证 Review Focus #1）。
  - 用例 3 `TestTechnicianFileWhitelist_CanViewOwnReportButBlockedOnOthers`（验证 `TECH-01`）：
    - 技师 A 完成本院检查单并上传附件 `fileA` -> 技师 A 调 `GET /medical-files/:fileA/view` 与 `/download` -> 断言 **200** 且审计表写入 `TECH_FILE_VIEW`/`TECH_FILE_DOWNLOAD`；
    - 技师 A 尝试调临床归档 PDF、同院技师 B 上传的附件 `fileB` 或外院附件 -> 全部断言 **403** 且写入 `HIGH` 级 `TECH_FILE_ACCESS_DENIED` 审计日志。
  - 用例 4 `TestSystemCreateUser_TechnicianRoleAndExcludedFromListDoctors`：管理员创建 `role="technician"` 用户返回 200（`user_no` 以 `TEC_` 开头），且 `GET /system/doctors` 不包含该技师。
  - 更新 `TestSecurity_Task5_TechnicianBlockedFromClinicalRoutes` 使用 `Role: "technician"` 并同步断言临床只读路由同样 403。

- [ ] **Step 2: 运行测试确认失败**
  - Run: `Set-Location backend; go test -count=1 -v ./controller -run "TestTechnician|TestSystemCreateUser_Technician|TestSecurity_Task5"`
  - Expected: FAIL（`technician` 被 `CreateUser` 拒绝、临床只读路由放行、`HasTechnicianOwnedFile` 未定义）。

- [ ] **Step 3: 实施后端五角色 RBAC 与最小附件白名单**
  - `backend/router/router.go`：
    - 移除所有路由上的 `middleware.RejectTechnicianClinicalAccess()`，改用纯显式 `RequireRoles(...)`：
      - 临床写/AI/跨院/破窗：`RequireRoles("doctor")`
      - `GET /medical-records`、`GET /medical-records/:id`、`GET /medical-records/:id/download`：`RequireRoles("doctor", "patient", "supervisor")`
      - `GET /patients`：`RequireRoles("doctor", "supervisor")`
      - `GET /patients/:id/infection-risks`、`GET /medical-records/:id/infection-risks`：`RequireRoles("doctor", "patient")`
      - `GET /exam-orders`：`RequireRoles("doctor", "technician", "patient", "supervisor")`
      - `POST /exam-orders/:id/process`、`POST /exam-orders/:id/complete`：`RequireRoles("doctor", "technician")`
      - `GET /medical-files/:id/view`、`GET /medical-files/:id/download`：`RequireRoles("doctor", "technician", "patient")`（注意：`supervisor` 与 `admin` 在 `AccessEngine` 本就禁止看/下附件，在路由层显式收紧更安全；请核对既有测试是否断言 `admin`/`supervisor` 的具体错误文案，如测试依赖 `AccessEngine` 文案则路由保留 `RequireRoles("doctor", "technician", "patient", "supervisor", "admin")` 由内层处理！）
      - `GET /system/hospitals`、`GET /system/departments`：`RequireRoles("admin", "supervisor", "doctor", "technician", "patient")`
      - `GET /system/doctors`：保持 `RequireRoles("admin", "supervisor", "doctor", "patient")`（`UserRepository.ListDoctors` 仅查 `role = 'doctor'`，天然排除 `technician`）。
  - `backend/middleware/rbac.go`：移除 `RejectTechnicianClinicalAccess()` 死逻辑（如无外部引用），保留注释说明五角色模型。
  - `backend/service/access_engine.go:356`：在 `if user.Role != "doctor"` 前显式增加 `if user.Role == "technician"` 分支返回 `Decision: "REJECTED"` + 清晰职责隔离文案。
  - `backend/repository/exam_order_repo.go`：新增 `HasTechnicianOwnedFile(technicianID, hospitalID, recordID uint64, ipfsCID string) (bool, error)`，查询 `medical_exam_orders` 中 `technician_id = ? AND hospital_id = ? AND record_id = ? AND ipfs_cid = ? AND ipfs_cid != ''` 计数 `> 0`。
  - `backend/controller/medical_controller.go`：
    - `ProcessExamOrder` (`:550`) 与 `CompleteExamOrder` (`:588`)：`role != "doctor" && role != "technician"`。
    - `retrieveAndDecryptMedicalFile` (`:752-780`)：当 `role == "technician"` 时走独立最小只读白名单分支——从 DB 实时加载 `techUser`，验证 `techUser.Role == "technician"`、`techUser.Status != "DISABLED"`、`techUser.HospitalID > 0`、所属医院 `Status == 1`、且 `HasTechnicianOwnedFile(...) == true`；放行时写 `TECH_FILE_VIEW`/`TECH_FILE_DOWNLOAD` 审计日志，拒绝时写 `HIGH` 级 `TECH_FILE_ACCESS_DENIED` 审计并返回 403。
  - `backend/controller/system_controller.go:238-286`：`CreateUser` 放行 `technician`，生成 `TEC_` 前缀；对 `doctor` 和 `technician` 强制校验 `hospital_id > 0` 且所属医院存在未停用、若传 `department_id > 0` 则科室存在且 `dept.HospitalID == dto.HospitalID`。

- [ ] **Step 4: 运行测试验证通过**
  - Run: `Set-Location backend; go test -count=1 -v ./controller -run "TestTechnician|TestSystemCreateUser_Technician|TestSecurity_Task5"`
  - Expected: PASS

---

### Task 1.3：AI Agent 与前端五角色切换（根治 `TECH-02` AI 绕过与 `TECH-04` 大小写分裂）

**Files:**
- Modify: `ai_agent/tools.py:119-137, 255-275`
- Modify: `ai_agent/agent.py:445-465`
- Test: `ai_agent/test_ai_boundary.py`
- Modify: `frontend/src/types/user.ts:5`
- Modify: `frontend/src/router/index.ts:19-24, 57-65, 88-108`
- Modify: `frontend/src/layouts/MainLayout.vue:67-75, 491-493, 524, 778-788, 840-849, 910-930, 1029-1063`
- Modify: `frontend/src/views/LoginView.vue:660-672`
- Modify: `frontend/src/views/PersonalView.vue:50-65, 130-145, 240-260`
- Modify: `frontend/src/views/admin/UserManagementView.vue:120-160, 470-555, 720-740`
- Modify: `frontend/src/components/AiAssistantDialog.vue:197-225`
- Test: `frontend/src/utils/__tests__/securityUtils.spec.ts` (或新增 `frontend/src/utils/__tests__/roleRouting.spec.ts`)

**Interfaces:**
- Consumes: Task 1.2 的 `role = "technician"` JWT 与后端接口。
- Produces: 前端类型 `UserRole = 'doctor' | 'technician' | 'patient' | 'admin' | 'supervisor'`；Python `ROLE_TOOL_ALLOWLIST["technician"] = set()`。

- [ ] **Step 1: 为 Python AI Agent 编写失败边界测试 (`ai_agent/test_ai_boundary.py`)**
  - 新增 `test_technician_role_blocked_from_all_clinical_tools`：签发 `role="technician"` JWT 调用 `chat_with_agent` 发送 `"查询张三最近的检查记录"`、`"核验病历1的防篡改状态"`、`"生成张三的SOAP摘要"` -> 断言 `tool_status == "DENIED_BY_RBAC"`（或明确拦截状态）且 `tool_called is None`，绝不调用 Go 临床接口。

- [ ] **Step 2: 运行 Pytest 确认失败**
  - Run: `pytest -p no:xonsh -v ai_agent/test_ai_boundary.py -k technician`
  - Expected: FAIL

- [ ] **Step 3: 实施 `ai_agent` 隔离与前端五角色适配**
  - `ai_agent/tools.py:119-137`：`ROLE_TOOL_ALLOWLIST` 显式加入 `"technician": set()`；在工具调用守卫中对 `technician` 统一拒绝并返回职责隔离提示。
  - `ai_agent/agent.py:449-455`：`_precheck_and_extract_context` 识别 `user_role == "technician"` 时直接短路返回职责隔离说明（`tool_status: "DENIED_BY_RBAC"`），既不调用 LLM 也不调用任何业务工具。
  - `frontend/src/types/user.ts:5`：`export type UserRole = 'doctor' | 'technician' | 'patient' | 'admin' | 'supervisor'`。
  - `frontend/src/router/index.ts`：
    - `doctor/lab-center` 改为 `meta: { roles: ['doctor', 'technician'] }`；
    - `homePathForRole`: `if (role === 'technician') return '/doctor/lab-center'`；
    - 移除 `username?.startsWith('tech_')` 特判，由标准 `meta.roles` 守卫统一隔离 `technician` 进入临床页。
  - `frontend/src/layouts/MainLayout.vue`：
    - `isLabTechnician` 改为 `computed(() => auth.user?.role === 'technician')`；
    - 侧边栏外层条件改为 `v-if="auth.user?.role === 'doctor' || auth.user?.role === 'technician'"`；
    - `<AiAssistantDialog v-if="auth.user?.role !== 'technician'" />`（不向技师展示临床检索悬浮窗）；
    - `getRoleName` / `getRoleTagType` / `userAffiliationDisplay` 补全 `technician`（展示“医技技师”与所属医院科室）。
  - `frontend/src/views/LoginView.vue:665`：改为 `if (res.data.user.role === 'technician') router.push('/doctor/lab-center')`。
  - `frontend/src/views/PersonalView.vue`：补全 `technician` 角色徽章与文案展示。
  - `frontend/src/views/admin/UserManagementView.vue`：角色下拉筛选、表格标签与建号表单新增“医技技师 (technician)”选项；`v-if="form.role === 'doctor' || form.role === 'technician'"` 展示医院/科室/职称输入。
  - `frontend/src/components/AiAssistantDialog.vue:197-224`：补充 `role === 'technician'` 防御分支返回空快捷词。

- [ ] **Step 4: 运行 Python 与前端测试验证通过**
  - Run: `pytest -p no:xonsh -v ai_agent/test_ai_boundary.py` 及 `Set-Location frontend; npx vue-tsc --noEmit; npx vitest run`
  - Expected: PASS

---

### Task 1.4：修复跨患者 IDOR 明文诊断泄露（`PAT-01`）与隐私锁防误显/防误撤（`PAT-03`）

**Files:**
- Modify: `backend/controller/authorization_controller.go:46-62, 103-116, 134-149, 182-209`
- Modify: `backend/controller/authorization_revoke_controller.go:45-70`
- Modify: `frontend/src/views/patient/AuthManagerView.vue:273-332`
- Modify: `frontend/src/types/access.ts:9`
- Test: `backend/controller/authorization_controller_test.go` (新增回归用例)

**Interfaces:**
- Produces:
  - `POST /api/v1/authorizations`: `scope_type == "ALL"` 强制清零 `RecordID = 0`；
  - `GET /api/v1/authorizations`: 患者视角强制过滤仅回填 `rec.PatientID == patientID` 且过滤掉内部 `auth_target_type == "PRIVATE"` 隐私锁行（或仅在显式 `?include_private=true` 返回并标记 `TargetName = "隐私保护锁（仅经治医生）"`）；默认患者授权列表**不混入 `PRIVATE` 锁**，杜绝误显示与误撤；
  - `DELETE /api/v1/authorizations/:id`: 明确拦截 `auth.AuthTargetType == "PRIVATE"` 返回 HTTP 400（`"隐私保护锁请前往「我的电子健康档案 → 访问权限设置」调整，禁止在对外授权列表中直接撤销"`）。

- [ ] **Step 1: 编写失败回归测试 (`backend/controller/authorization_controller_test.go`)**
  - `TestCreateAuthorization_AllScopeClearsRecordIDAndPreventsCrossPatientIDOR`：患者 A 提交 `{"auth_target_type":"ALL_DOCTORS","scope_type":"ALL","record_id":<患者B病历ID>,"days":1}` -> 断言落库 `record_id == 0`，且 `GET /api/v1/authorizations` 不含患者 B 的 `record_no` 或 `diagnosis`。
  - `TestListAuthorizations_PatientHidesInternalPrivateLockAndRevokeBlocksPrivate`：患者将病历设为 `PRIVATE` -> 断言 `GET /api/v1/authorizations` 不再返回伪装的空白医院授权行；直接调用 `DELETE /api/v1/authorizations/:privAuthID` 断言返回 **400** 且该 `PRIVATE` 锁仍保持 `ACTIVE`。

- [ ] **Step 2: 运行测试确认失败**
  - Run: `Set-Location backend; go test -count=1 -v ./controller -run "TestCreateAuthorization_AllScope|TestListAuthorizations_PatientHidesInternalPrivate"`
  - Expected: FAIL

- [ ] **Step 3: 实施 `PAT-01` 与 `PAT-03` 修复**
  - `backend/controller/authorization_controller.go`：
    - `CreateAuthorization`: `if req.ScopeType == "ALL" { req.RecordID = 0 }`（放于入链与落库之前）。
    - `ListAuthorizations`:
      - 患者视角跳过 `a.AuthTargetType == "PRIVATE"` 行（隐私锁由健康档案页专属管理，不混入对外授权列表）；
      - 回填 `recMap[list[i].RecordID]` 时对 `role == "patient"` 增加强制断言 `if rec.PatientID == patientID` 才写入 `RecordNo/RecordDiagnosis/RecordDepartment/RecordHospitalName`；
      - 若监管等其他视角保留 `PRIVATE` 行，补全 `list[i].TargetName = "隐私保护锁 (私密受控)"`。
  - `backend/controller/authorization_revoke_controller.go:50`：校验到 `auth.AuthTargetType == "PRIVATE"` 直接返回 400 拒绝撤销。
  - `frontend/src/types/access.ts:9`：为 `AuthTargetType` 补上 `'PRIVATE'`；`frontend/src/views/patient/AuthManagerView.vue:273-332`：补充 `v-else-if="row.auth_target_type === 'PRIVATE'"` 防御渲染（展示灰色“隐私保护锁”标签且禁用撤销按钮），避免任何历史接口或异常数据再次被 `v-else` 误渲染为“医院机构”。

- [ ] **Step 4: 运行测试验证通过**
  - Run: `Set-Location backend; go test -count=1 -v ./controller -run "TestCreateAuthorization|TestListAuthorizations|TestRevoke"`
  - Expected: PASS

---

### Task 1.5：单份病历显式策略严格覆盖并屏蔽全局 `ALL`（`PAT-02`）

**Files:**
- Modify: `backend/service/access_policy_service.go:57-96, 193-270`
- Modify: `backend/repository/auth_policy_repo.go:407-567` (仅核对确认同构与注释，必要时微调时间顺序精度)
- Test: `backend/controller/access_policy_override_test.go` (Create)

**Interfaces:**
- Produces: `AccessPolicyService.SetRecordAccessPolicy` 在设置单份 `DOCTOR` 或 `HOSPITAL` 策略时，原子确保该病历存在早于新白名单记录的 `SINGLE PRIVATE` 排他锁基线（同一事务内先落 `PRIVATE` 锁再落白名单 `SINGLE` 授权，`newAuth.CreatedAt > privLock.CreatedAt` 或 `newAuth.ID > privLock.ID`），令 `EvaluateConsentInAuthorizations` 与 `DoctorConsentIndex.Evaluate` 严格实现：
  1. 命中单份白名单的医生/医院 -> `ALLOWED`；
  2. 未命中单份白名单的其他医生（即使患者开启了全局 `ALL_DOCTORS` / 全局 `HOSPITAL` 或同院同事） -> `REJECTED` / `NEED_BREAK_GLASS`（绝不回落全局 `ALL`）；
  3. 患者后续在 `AuthManagerView` 撤销该单份白名单后 -> 病历安全回落为 `PRIVATE`（验证 Review Focus #3）；
  4. 患者后续对单份设为 `ALL_DOCTORS` -> 撤销 `SINGLE PRIVATE` 锁并放行全体医生；
  5. 增补型审批（`ApproveRequest`）与破窗（`AUTH_EMG*`）不插 `PRIVATE` 锁 -> 不误杀既有全局医院授权（验证 Review Focus #2）。

- [ ] **Step 1: 编写失败回归测试 `backend/controller/access_policy_override_test.go`**
  - 用例 1 `TestSingleRecordDoctorPolicy_BlocksGlobalAllDoctorsFallback`：患者先设全局 `ALL_DOCTORS` -> 再调 `POST /medical-records/:id/access-policy` 设单份仅限医生 A -> 断言医生 A 调 `GET /medical-records/:id` 与 `GET /medical-records` 均 **ALLOWED / `has_access=true`**，外院医生 B 调 `GET /medical-records/:id` 返回 **403** 且 `GET /medical-records` 中 `has_access=false`（脱敏）。
  - 用例 2 `TestSingleRecordHospitalPolicy_BlocksOtherHospitalUnderGlobalAll`：同上逻辑验证单份指定 `HOSPITAL 1` 拦截医院 2 医生。
  - 用例 3 `TestSingleRecordWhitelistRevoked_FallsBackToPrivateNotGlobalAll`：承接用例 1，患者撤销医生 A 的 `SINGLE DOCTOR` 授权 -> 断言医生 A 与医生 B 均被 403 拦截（不泄露回全局 `ALL_DOCTORS`）。
  - 用例 4 `TestAdditiveConsentApproval_DoesNotBlockGlobalHospitalAuth`：患者设全局 `HOSPITAL 1`，外院医生 B 获单份同意审批后，医院 1 医生仍可正常访问该病历。

- [ ] **Step 2: 运行测试确认失败**
  - Run: `Set-Location backend; go test -count=1 -v ./controller -run "TestSingleRecord|TestAdditiveConsent"`
  - Expected: FAIL（用例 1/2 中医生 B 被全局 `ALL_DOCTORS` 放行）。

- [ ] **Step 3: 实施 `SetRecordAccessPolicy` 排他锁基线**
  - 在 `backend/service/access_policy_service.go` 的 `commitAndReplaceAuthorization` 增加参数或独立 helper `ensureExclusivePrivateBaseline`：当 `scopeType == "SINGLE"` 且 `targetType` 为 `"DOCTOR"` 或 `"HOSPITAL"` 时：
    - 若当前 `oldAuths` 中尚无活跃 `SINGLE PRIVATE` 锁，则在本地事务内先创建一条 `SINGLE PRIVATE` 基线锁（`CreatedAt = now.Add(-1 * time.Second)`、`EndTime = now.Add(3650 * 24 * time.Hour)`，同步上链/补偿），再创建 `newAuth`（`CreatedAt = now`），确保 `IsAuthorizationNewerThan(*newAuth, privLock) == true` 恒成立！
    - 若已有活跃 `SINGLE PRIVATE` 锁且其 `CreatedAt >= now`，将 `newAuth.CreatedAt` 置为 `privLock.CreatedAt.Add(time.Second)`，防止同秒内修改导致 `IsAuthorizationNewerThan` 失效。
  - 核查 `medical_query_service.go:233-247`（患者视角 `patientSingleAuthByRecord`）：因 `patientAuths` 按 `created_at DESC, id DESC` 排序，`newAuth` 排在 `privLock` 之前，患者列表页依然准确显示 `仅限【医生 A】专属调阅`；一旦 `newAuth` 被撤销，列表页自动显示 `私密受控`！

- [ ] **Step 4: 运行 P0-Batch 1 全量门禁**
  - Run Go: `Set-Location backend; go vet ./...; go test -count=1 ./...`
  - Run Python: `pytest -p no:xonsh -v ai_agent tamper_tool`
  - Run Frontend: `Set-Location frontend; npx vue-tsc --noEmit; npx vitest run; npm run build`
  - Expected: **ALL PASS** -> 汇报 P0-Batch 1 结果并待用户确认后进入 P0-Batch 2。

---

## P0-Batch 2：急救随访死锁、职业暴露预警、AI 篡改防护与诊疗并发锁（5 项：`DOC-01` / `DOC-02` / `DOC-03` / `DOC-04` / `DOC-05`）

### Task 2.1：解除急救破窗 24h 随访死锁并统一列表与详情风控门禁（`DOC-01`）

**Files:**
- Modify: `backend/service/access_engine.go:425-512`
- Modify: `backend/service/medical_query_service.go:397-460`
- Test: `backend/controller/break_glass_followup_test.go` (Create)

**Interfaces:**
- Produces: `AccessEngine.Evaluate` 在确认医生持有有效 24h 无异议/无违规的破窗事件（`FindRecentActiveEvent`）且非 `RESTRICTED`、非 `HIGH` 风险时，直接走急诊随访通道放行（不再因 `AUTH_EMG*` 落入普通 `hasConsent` 分支导致夜间 >30 分钟或白天 `RULE-F1` 403 死锁）；同时 `medical_query_service.go` 对 `BREAK_GLASS` 同样执行 `HIGH` 风险拦截（消除列表页泄露明文与详情页 403 的不一致）。

- [ ] **Step 1: 编写失败回归测试 `backend/controller/break_glass_followup_test.go`**
  - 用例 1 `TestBreakGlassFollowup_AllowedAtNightAfter30Minutes`：冻结风控时钟至夜间 20:00 CST -> 医生执行 `BreakGlass` -> 推进时钟 +45 分钟（仍在 24h 内）-> 调用 `GET /medical-records/:id` 与 `GET /medical-records/:id/download` -> 断言 **200 OK**（而非 403 `PENDING_CONFIRM`）。
  - 用例 2 `TestBreakGlassFollowup_AllowedUnderFrequencyRule`：白天医生 5 分钟内连续访问同一患者 3 次（触发 `RULE-F1 +25`）后访问已破窗记录 -> 断言 `GET /medical-records/:id` 返回 **200 OK**。
  - 用例 3 `TestBreakGlassFollowup_BlockedWhenHighRiskOnBothListAndDetail`：构造 `HIGH` 风险异常医生（如 30 天内存在违规/高频爆发达 HIGH 阈值）-> 断言 `GET /medical-records`（列表）与 `GET /medical-records/:id`（详情）**一致拦截并脱敏**（列表不再返回 `has_access: true` 明文）。

- [ ] **Step 2: 运行测试确认失败**
  - Run: `Set-Location backend; go test -count=1 -v ./controller -run "TestBreakGlassFollowup"`
  - Expected: FAIL（用例 1/2 报 403 `PENDING_CONFIRM`，用例 3 列表仍泄露明文）。

- [ ] **Step 3: 实施 `AccessEngine` 与 `MedicalQueryService` 同构修复**
  - `backend/service/access_engine.go:464-510`：
    - 在进入 Branch A 前（或在 Branch A `eval.Level == "MEDIUM"` 处），检查是否存在活跃 24h 破窗事件（`user.Status != "RESTRICTED" && eval.Level != "HIGH"` 且 `DefaultEmergencyRepository.FindRecentActiveEvent(user.ID, record.PatientID, req.RecordID, now.Add(-24*time.Hour))` 命中）——若命中，走急诊 24h 随访直通 `ALLOWED`（`IsEmergency: true`），绕开普通跨院 `PENDING_CONFIRM` 死锁；若 `eval.Level == "HIGH"` 仍严格 `REJECTED`！
  - `backend/service/medical_query_service.go:438-459`：
    - 移除 `list[i].AccessType != "BREAK_GLASS"` 的全盘风控豁免，改为：
      - 若 `eval.Level == "HIGH"` -> **所有非本人通道（含 `BREAK_GLASS`）一律 `HasAccess = false` + 脱敏**；
      - 若 `eval.Level == "MEDIUM"` -> `BREAK_GLASS` 通道豁免 `PENDING_CONFIRM`（与详情页 24h 随访直通完全同构），其他非破窗通道保持原有 `recentConfirm` 规则。

- [ ] **Step 4: 运行测试验证通过**
  - Run: `Set-Location backend; go test -count=1 -v ./controller -run "TestBreakGlassFollowup"`
  - Expected: PASS

---

### Task 2.2：急救检索页接入传染病职业暴露预警接口（`DOC-02`）

**Files:**
- Modify: `frontend/src/views/doctor/PatientEmergencySearchView.vue` (导入 `getPatientInfectionRisksApi`，在选中患者与批量破窗后调用，并渲染防串扰的 `infection_alert`)
- Test: `frontend/src/utils/__tests__/emergencyPatientUtils.spec.ts` (或新增 `emergencyInfectionAlert.spec.ts`)

**Interfaces:**
- Consumes: `getPatientInfectionRisksApi(patientId)`（[frontend/src/api/medical.ts](file:///e:/EnglishEncoding/competition/last/MedTrust/frontend/src/api/medical.ts)）

- [ ] **Step 1: 编写/补充前端单元测试验证预警态判定逻辑**
  - 覆盖 3 态：`LEVEL_3_ENHANCED_PRECAUTION`（脱敏破窗前，必须展示三级增强防护告警）、`HIGH_RISK`（授权/破窗后，展示具体传染源与防护指引）、无风险（`has_risk === false` 且已加载成功时才展示“常规一级防护即可”）；接口加载中/失败时展示“风险核查中 / 核查失败请按标准预防”，绝不误报绿色安全。

- [ ] **Step 2: 修改 `PatientEmergencySearchView.vue`（保持巨石组件结构不动，仅做最小精准接入）**
  - 引入 `getPatientInfectionRisksApi`；
  - 维护 `infectionAlertLoading`、`infectionAlertError` 与请求序号防竞态令牌（`infectionReqSeq++`，防止快速切换患者 A -> B 时 A 的慢响应覆盖 B）；
  - 在 `selectPatient(patient)` 及批量破窗成功刷新后调用 `fetchPatientInfectionAlert(patient.id)`，将结果写入 `selectedPatient.value.infection_alert`；
  - 卡片 6 区分“加载中 / 加载失败（须采取标准防护）/ 高危预警（含脱敏三级防护提示）/ 确证无高危传染源”4 态展示。

- [ ] **Step 3: 运行前端类型检查与单测验证通过**
  - Run: `Set-Location frontend; npx vue-tsc --noEmit; npx vitest run`
  - Expected: PASS

---

### Task 2.3：AI 辅助诊断强制隔离已篡改病历（`DOC-03`）

**Files:**
- Modify: `backend/service/ai_diagnostic_service.go:50-140, 189-335`
- Modify: `frontend/src/types/clinical.ts` (补充 `excluded_tampered_count` / `excluded_tampered_records` 可选字段)
- Modify: `frontend/src/components/AiDiagnosticDialog.vue:85-105`
- Test: `backend/service/ai_diagnostic_tamper_test.go` (Create)

**Interfaces:**
- Produces: `AIDiagnosticReport` 新增字段 `ExcludedTamperedCount int` (`json:"excluded_tampered_count,omitempty"`) 与 `ExcludedTamperedRecords []string` (`json:"excluded_tampered_records,omitempty"`)；篡改病历绝不进入 SOAP、处方线索、矛盾分析、时间轴及外部 LLM Prompt。

- [ ] **Step 1: 编写失败回归测试 `backend/service/ai_diagnostic_tamper_test.go`**
  - 场景 A（混合病历）：患者有 1 份正常授权病历 + 1 份 `integrity_status = 'TAMPERED'` 病历（含特征篡改词 `"伪造诊断_TAMPER_XYZ"`）-> 调用 `AnalyzePatientDiagnosticCorrelationWithContext` -> 断言报告正文（`SOAPSummary`、`HiddenAllergyClues`、`RecommendedTreatment`、`TimelineCorrelation`、`RawPrompt`）均**不包含** `"伪造诊断_TAMPER_XYZ"`，且 `ExcludedTamperedCount == 1`、`ExcludedTamperedRecords` 包含该 `RecordNo`，`PostVerificationGuard` 明确提示已自动剔除 1 份异常篡改病历。
  - 场景 B（全部已授权病历均被篡改）：断言拒绝生成误导性临床建议并返回明确篡改隔离告警（而非拿篡改内容出 SOAP）。

- [ ] **Step 2: 运行测试确认失败**
  - Run: `Set-Location backend; go test -count=1 -v ./service -run "TestAIDiagnostic_ExcludesTamperedRecords"`
  - Expected: FAIL

- [ ] **Step 3: 实施 `ai_diagnostic_service.go` 与 `AiDiagnosticDialog.vue` 修复**
  - `backend/service/ai_diagnostic_service.go`：在 `ValidateAuthorizedRecordScope` 之后、任何规则提取与 LLM Prompt 组装之前，过滤 `r.IsTampered || strings.EqualFold(r.IntegrityStatus, "TAMPERED")` 的记录到 `excludedTampered`，仅将干净的 `trustedRecords` 喂给下游分析；若 `len(excludedTampered) > 0`，填充 `ExcludedTamperedCount`/`ExcludedTamperedRecords`，并将 `PostVerificationGuard` 更新为警示文案（若干净病历为 0 且存在篡改病历，返回明确错误提示先执行防篡改核验与恢复）。
  - `frontend/src/components/AiDiagnosticDialog.vue:85-105`：当 `report.excluded_tampered_count > 0` 时，在弹窗顶部渲染醒目红色 `el-alert`，列出被自动隔离的篡改病历编号，不再仅展示绿色 `PASSED`。

- [ ] **Step 4: 运行测试验证通过**
  - Run: `Set-Location backend; go test -count=1 -v ./service -run "TestAIDiagnostic"` 及 `Set-Location frontend; npx vue-tsc --noEmit`
  - Expected: PASS

---

### Task 2.4：诊疗终诊状态机 CAS 防重 + 多检查单/终诊并发排他锁（`DOC-04` / `DOC-05`）

**Files:**
- Modify: `backend/repository/db.go:25-68` (在 `TxRunner` 新增 `FirstForUpdate` 与 `FindWhere`)
- Modify: `backend/service/encounter_service.go:282-513, 526-789`
- Modify: `backend/controller/medical_controller.go:695-722`
- Modify: `backend/service/medical_upload_service.go:90-92` (直传强制归档态 `COMPLETED`，禁止带中间态上链)
- Test: `backend/service/encounter_concurrency_test.go` (Create)

**Interfaces:**
- Produces:
  - `TxRunner.FirstForUpdate(dest interface{}, id uint64) error`（基于 `gorm.io/gorm/clause.Locking{Strength: "UPDATE"}` 对行加排他锁）
  - 新增哨兵错误 `ErrEncounterPendingExams = errors.New("尚有未完成的医技检查申请单，请等待检验/影像中心回传结果后再下达最终确诊")`（控制器映射 HTTP **409 Conflict**）
  - `CompleteEncounterFinal` 事务内行锁 + 终态校验（`rec.Status == "COMPLETED" || rec.FabricTxID != ""` -> 409）+ 未完检查单拦截（存在 `status != 'COMPLETED'` -> 409）；失败自动通过 `defer` 清理本请求新上传的孤儿 IPFS 块，绝不碰已有文件。
  - `CompleteExamOrder` 在 `repository.Transaction` 内先 `FirstForUpdate(&rec, order.RecordID)`，在锁内重查 `allOrders`、校验 `rec.Status != "COMPLETED" && rec.FabricTxID == ""`、原子追加结果与推进 `PROCESSING_EXAM` / `EXAM_COMPLETED`。

- [ ] **Step 1: 编写失败回归与并发测试 `backend/service/encounter_concurrency_test.go`**
  - 用例 1 `TestCompleteEncounterFinal_RejectsAlreadyCompletedOrAnchored`：
    - (a) 模拟 `Status == "COMPLETED"` 且 `FabricTxID == ""`（链待补偿态）重调 `CompleteEncounterFinal` -> 断言返回 `ErrEncounterAlreadyCompleted` (409) 且 `medical_files` 数量不增加；
    - (b) 模拟带 `FabricTxID != ""` 的记录调 `CompleteEncounterFinal` -> 断言 409 且 MySQL 临床字段不被修改。
  - 用例 2 `TestCompleteEncounterFinal_RejectsWhenPendingExamOrdersExist`：存在 `PENDING` 或 `PROCESSING` 检查单时调 `CompleteEncounterFinal` -> 断言返回 `ErrEncounterPendingExams` (409)。
  - 用例 3 `TestCompleteExamOrder_ConcurrentMultiOrders_NoLostUpdateOrStuckState`：同一就诊单建 2 张检查单，使用 `sync.WaitGroup` + `goroutine` 并发调用 `CompleteExamOrder` -> 断言两单均成功、`medical_records.status == "EXAM_COMPLETED"` 且 `exam_result` 同时包含两张检查单的结果（不丢失、不卡死 `PROCESSING_EXAM`）。
  - 用例 4 `TestCompleteEncounterFinal_ConcurrentDoubleSubmit_OnlyOneSucceedsAndRemainsVerified`：2 个 goroutine 并发调用 `CompleteEncounterFinal` -> 断言恰有 1 个成功、1 个返回 `ErrEncounterAlreadyCompleted`、`medical_files` 仅增 1 份归档 PDF、随后 `VerifyRecord` 保持 **VERIFIED**（非 `TAMPERED`，同时验证 Review Focus #4）。

- [ ] **Step 2: 运行测试确认失败**
  - Run: `Set-Location backend; go test -count=1 -v ./service -run "TestCompleteEncounterFinal_|TestCompleteExamOrder_Concurrent"`
  - Expected: FAIL

- [ ] **Step 3: 实施 `TxRunner` 行锁、`CompleteExamOrder` 与 `CompleteEncounterFinal` 原子状态机**
  - `backend/repository/db.go`：引入 `gorm.io/gorm/clause`，为 `TxRunner` 增加 `FirstForUpdate(dest interface{}, id uint64) error` 与 `WhereFind(dest interface{}, query interface{}, args ...interface{}) error`。
  - `backend/service/encounter_service.go`：
    - `CompleteExamOrder`：保留 IPFS 加密上传在锁外（避免长事务锁表），但将 `rec` 重读（`tx.FirstForUpdate`）、`rec.Status == "COMPLETED" || rec.FabricTxID != ""` 终态检查、`allOrders` 查询、`exam_result` 汇总与 `rec.Status` 推进全部移入 `repository.Transaction` 行锁内执行；失败时 `defer` 删除 `uploadedCID`。
    - `CompleteEncounterFinal`：
      - 控制器预检改为 `if existing.Status == "COMPLETED" || existing.FabricTxID != ""`（修正 `&&` 为 `||`），并映射 `ErrEncounterPendingExams` -> HTTP 409；
      - 服务层在执行 PDF 生成前先做快速预检（终态检查 + 未完检查单检查），随后在 MySQL 事务内 `tx.FirstForUpdate(&lockedRec, p.RecordID)` 再次做权威终态校验（`lockedRec.Status == "COMPLETED" || lockedRec.FabricTxID != ""` -> `ErrEncounterAlreadyCompleted`）与未完检查单校验（`ErrEncounterPendingExams`），用条件更新/行锁写入 `lockedRec` + `fileRecord` + `outboxTask`，彻底消除并发双重落库。
  - `backend/service/medical_upload_service.go:90-92`：直传接口强制归档 `rec.Status = "COMPLETED"`（禁止把未完中间态直接锚定上链）。

- [ ] **Step 4: 运行 P0-Batch 2 全量门禁**
  - Run Go: `Set-Location backend; go vet ./...; go test -count=1 ./...`
  - Run Chaincode: `Set-Location chaincode; go test -count=1 -v ./...`
  - Run Python: `pytest -p no:xonsh -v ai_agent tamper_tool`
  - Run Frontend: `Set-Location frontend; npx vue-tsc --noEmit; npx vitest run; npm run build`
  - Expected: **ALL PASS** -> 汇报 P0-Batch 2 结果并待用户确认后进入 P0-Batch 3。

---

## P0-Batch 3：改密会话续期与账号/临时密码防锁死（2 项：`G-01` / `ADM-01`）

### Task 3.1：修改密码无缝签发新 JWT + 生产环境 `must_change_pwd` 引导闭环（`G-01`）

**Files:**
- Modify: `backend/service/auth_service.go:592-621`
- Modify: `backend/controller/auth_controller.go:260-284`
- Modify: `frontend/src/api/auth.ts:34-40`
- Modify: `frontend/src/views/PersonalView.vue:1-60, 1005-1035`
- Modify: `frontend/src/layouts/MainLayout.vue:964-1027`
- Test: `backend/controller/auth_controller_test.go` (新增改密续期回归测试)

**Interfaces:**
- Produces:
  - `PUT /api/v1/auth/password` 成功响应 `Data: { "token": "<new_jwt>", "user": <sanitized_user> }`（向后兼容旧客户端，新客户端接管新 Token 并平滑重连 SSE；旧设备/旧 Token 依然因 `password_changed_at_ns` 立刻失效！）。
  - 保证 `newJWT.IssuedAtNano >= password_changed_at_ns`（精确到纳秒：先写 `nowNs := time.Now().UnixNano()`，签发新 Token 时显式传入或确保 `GenerateToken` 时间 `>= nowNs`，验证 Review Focus #5）。

- [ ] **Step 1: 编写失败回归测试 (`backend/controller/auth_controller_test.go`)**
  - `TestChangePassword_RevokesOldTokenAndReturnsValidNewToken`：
    - 用户登录拿 `oldToken` -> 调用 `PUT /api/v1/auth/password` -> 断言 200 且响应 `data.token` 非空、`data.user.must_change_pwd == false`；
    - 用 `oldToken` 调 `GET /api/v1/auth/profile` -> 断言 **401**（旧会话立即吊销）；
    - 用 `newToken` 调 `GET /api/v1/auth/profile` 与 `POST /api/v1/auth/ticket` -> 断言 **200 OK**（当前会话零中断！）。

- [ ] **Step 2: 运行测试确认失败**
  - Run: `Set-Location backend; go test -count=1 -v ./controller -run "TestChangePassword_RevokesOldToken"`
  - Expected: FAIL（当前 `data` 为 `nil`）。

- [ ] **Step 3: 实施后端重签 Token 与前端 `must_change_pwd` 闭环**
  - `backend/service/auth_service.go`：`ChangePasswordWithContext` 返回更新后的 `*model.User`（已置 `MustChangePwd = false`、`PasswordChangedAtNs = nowNs`）；在 `middleware.GenerateToken(u)` 中保证 `iatNs := now.UnixNano(); if u.PasswordChangedAtNs > iatNs { iatNs = u.PasswordChangedAtNs }`，彻底杜绝同纳秒误杀。
  - `backend/controller/auth_controller.go:273-283`：改密成功后签发 `newToken`，返回 `Data: gin.H{"token": newToken, "user": updatedUser}`。
  - `frontend/src/views/PersonalView.vue`：
    - 改密成功后若返回 `res.data?.token`，调用 `auth.setToken(res.data.token)` 与 `auth.setUser(...)`，再触发 SSE 用新 Token 重新建连（不再等待 5 秒后被 401 踢出）；
    - 当 `auth.user?.must_change_pwd === true` 时，在页面顶部渲染醒目警告横幅（`"首次登录或管理员已重置密码，请先修改登录密码后解锁全部功能"`）并自动打开修改密码弹窗。
  - `frontend/src/layouts/MainLayout.vue:964-1027`：当 `auth.user?.must_change_pwd === true` 时，暂停挂载期的 `checkPendingConsent()`、`fetchHeaderNotifications()` 与 `connectSSE()`，待改密完成后（监听 `auth.user?.must_change_pwd` 变为 `false`）再启动 SSE 与通知拉取，彻底消除 403 刷屏。

- [ ] **Step 4: 运行测试验证通过**
  - Run: `Set-Location backend; go test -count=1 -v ./controller -run "TestChangePassword"` 及 `Set-Location frontend; npx vue-tsc --noEmit`
  - Expected: PASS

---

### Task 3.2：挂载 `ResetUserPassword` 路由 + 管理员临时密码一次性弹窗与重置入口（`ADM-01`）

**Files:**
- Modify: `backend/router/router.go:125-138` (新增 `POST /system/users/:id/reset-password`)
- Modify: `tests/golden/routes.txt` (新增 `POST    /api/v1/system/users/:id/reset-password`，88 → 89 条)
- Modify: `backend/controller/system_controller.go:164-215` (校验非自重置或合理日志，保持 `ResetUserPassword` 行为并清除 `failed_login_count`/`locked_until`)
- Modify: `backend/repository/user_repo.go:137-154` (`UpdatePasswordWithPolicy` 顺带清零 `failed_login_count=0, locked_until=nil` 让重置密码也能解救被锁账号)
- Modify: `frontend/src/api/system.ts:55-65` (修正 `createUserApi` 返回类型 + 新增 `resetUserPasswordApi`)
- Modify: `frontend/src/views/admin/UserManagementView.vue:244-275, 425-455, 495-500, 810-830`
- Test: `backend/controller/system_controller_test.go` (新增建号临时密码与重置密码回归测试)

**Interfaces:**
- Produces:
  - 路由：`POST /api/v1/system/users/:id/reset-password`（中间件：`RequireRoles("admin")` + `RateLimitMiddleware(20, time.Minute)`）
  - 响应：`{ code: 200, message: "...", data: { user_id, username, temp_password?, notice? } }`
  - 前端：`createUserApi` 返回 `ApiEnvelope<{ user: User; temp_password?: string; notice?: string }>`；`resetUserPasswordApi(id, data?: ResetPasswordReq)`

- [ ] **Step 1: 编写失败回归测试 (`backend/controller/system_controller_test.go`)**
  - `TestAdminResetUserPassword_RouteMountedAndGeneratesUsableTempPassword`：
    - 非管理员（doctor/patient/supervisor/technician）调用 `POST /api/v1/system/users/:id/reset-password` -> 断言 **403**；
    - 管理员调用（空 body）-> 断言 **200**，返回 10 位 `temp_password`，原密码登录失败，使用 `temp_password` 登录成功且原旧 JWT 被 401 吊销；
    - 验证 `tests/golden/routes.txt` 包含该路由并通过 `TestGoldenRoutes`。

- [ ] **Step 2: 运行测试确认失败**
  - Run: `Set-Location backend; go test -count=1 -v ./controller -run "TestAdminResetUserPassword"`
  - Expected: FAIL（404 路由未注册）。

- [ ] **Step 3: 实施路由挂载、黄金路由更新与前端临时密码弹窗**
  - `backend/router/router.go:132` 旁新增：
    ```go
    authGroup.POST("/system/users/:id/reset-password", middleware.RequireRoles("admin"), middleware.RateLimitMiddleware(20, time.Minute), controller.DefaultSystemController.ResetUserPassword)
    ```
  - `tests/golden/routes.txt` 按字典序插入 `POST    /api/v1/system/users/:id/reset-password`。
  - `backend/repository/user_repo.go:137-154`：`UpdatePasswordWithPolicy` 同步更新 `"failed_login_count": 0, "locked_until": nil`。
  - `frontend/src/api/system.ts`：
    - 修正 `createUserApi` 泛型为 `ApiEnvelope<{ user: User; temp_password?: string; notice?: string }>`；
    - 新增 `resetUserPasswordApi(id: number | string, data?: ResetPasswordReq)` 调用 `POST /system/users/${id}/reset-password`。
  - `frontend/src/views/admin/UserManagementView.vue`：
    - 建号表单密码占位符更新为 `"留空将自动生成10位随机临时密码，或填≥8位含字母数字密码"`；
    - `submitAddUser()` 成功且存在 `res.data?.temp_password` 时，弹出不可误点遮罩关闭的 `ElMessageBox.alert` 明确展示用户名与一次性临时密码并提供一键复制按钮（强提醒“仅展示这一次，请立即复制交付用户”）；
    - 在用户表格操作列与用户详情抽屉增加「重置密码」按钮（二次确认后调用 `resetUserPasswordApi`，同样用一次性弹窗展示随机临时密码，支持一键复制）。

- [ ] **Step 4: 运行 P0 终验全栈门禁**
  - Run Go: `Set-Location backend; go vet ./...; go test -count=1 ./...`（含 `TestGoldenRoutes` 89 条路由全绿）
  - Run Chaincode: `Set-Location chaincode; go test -count=1 -v ./...`
  - Run Python: `pytest -p no:xonsh -v ai_agent tamper_tool`
  - Run Frontend: `Set-Location frontend; npx vue-tsc --noEmit; npx vitest run; npm run build`
  - 红线复核：确认 `REC20250501001~003` 验真全绿 + 演示账号 `123456`（含 `tech_lab_a` 新角色 `technician`）正常登录。
  - Expected: **ALL PASS** -> 汇报 P0 全绿验收结果，随后基于最新代码细化 P1 文件级实施计划。

---

# 第三部分：P1 与 P2 滚动细化骨架（待前一阶段全绿后逐批展开文件级计划）

> **滚动规划规则**：P0 全绿后，先重新检查最新行号与依赖，展开 **P1 文件级详细计划** 经您确认后执行；P1 全绿后再展开 **P2 文件级详细计划**。以下锁定每批次的范围边界、核心改动模块与架构契约，确保不漏项、不返工。

## P1 阶段骨架：核心业务全角色闭环（4 个小批次，29 项问题）

### P1-Batch 1：医生本地诊疗、跨院联查与急救检索闭环（8 项：`DOC-06` ~ `DOC-13`）
- **前置条件**：P0 全绿（`DOC-01~05` 就位）。
- **核心改动模块与目标**：
  - `DOC-06`（初诊跳跨院联查 0 结果）：`DoctorRecordsView.vue` + `useCrossRecordQuery.ts` 优先按 `patient_id` 精准检索，搜索框展示患者姓名而非星号脱敏身份证。
  - `DOC-07`（多患者终诊标签串病历）：`DoctorRecordsView.vue` + `useEncounterWorkflow.ts` 按 `recordId` 维护独立 `finalForm` Map，提交后自动关闭对应子标签并重置表单。
  - `DOC-08`（非图片检查附件打不开 + 终诊隐藏附件）：`MedicalRecordUploadDialog.vue` / `RecordDetailWorkstation.vue` 非图片附件改接 `/medical-files/:file_id/view` & `/download`；`FinalDiagnosisDialog.vue` 增设附件预览入口。
  - `DOC-09`（院感“家族史”跨字段吞阳性 + 本人病历误降级 `DEIDENTIFIED`）：`infection_service.go` 改为逐字段独立过滤避免跨字段污染；`medical_query_service.go` `GetRecordByID` 与 `GetRecordInfectionRisks` 传入当前调用者授权集合。
  - `DOC-10`（跨院调阅幽灵申请/重复申请/强制破窗/`ALL` 降级 `SINGLE`）：拆分只读风险预检与显式建单、增加活跃待审幂等去重、解析 403 `PENDING_CONFIRM` 响应、选 `ALL` 时传 `patient_id` + `record_id=0`。
  - `DOC-11`（批量破窗波及已授权/本人记录致误报高频可疑）：`emergency_access_controller.go` 仅对真正未获权的记录执行破窗，无可解锁项返明确提示而非生成垃圾单；同批破窗防自触发 `recentBursts > 8`。
  - `DOC-12`（急救检索详情绕过 `GetByID` + `GET /patients` 泄露生命体征 + 分诊卡误导）：点击详情走 `getRecordDetailApi`；`GET /patients` 不跨权泄露未授权生命体征；“未登记”血型/过敏/密钥改显警示或中性态，使用真实 `department_name`。
  - `DOC-13`（本地接诊缺本院筛选 + 同事待终诊错显“终诊”按钮）：`useDoctorRecordList.ts` 传 `hospital_id` 与分页；`EncounterTriageQueuePanel.vue` 仅对 `row.doctor_id === auth.user?.id` 显示终诊按钮。

### P1-Batch 2：患者隐私策略、监督审核状态机（含链码升级）与医技检查单隔离（11 项：`PAT-04`~`09` + `SUP-01`~`04` + `TECH-03`）
- **前置条件**：P0-B1/B2 全绿。
- **核心改动模块与目标**：
  - `SUP-02`（**决策 2 落地 — 提前结案后患者异议自动重开**）：
    - `chaincode/medical_contract.go`: `UpdateEmergencyStatus` 允许 `CLOSED_APPROVED -> UNDER_INVESTIGATION`（仅当由患者异议重开标志/动作触发），保持 `CLOSED_VIOLATION` 严格不可逆，补齐链码单测。
    - `backend/service/emergency_service.go`: `SubmitPatientFeedback(OBJECTED)` 检测到 `audit_status == "CLOSED_APPROVED"` 时，原子重开为 `UNDER_INVESTIGATION`、同步上链、阻断 24h 内 `AUTH_EMG*`、并向在线监管员推送实时 SSE 告警；`EmergencyAuditView.vue` 对 `patient_feedback === 'PENDING'` 显示温和提示“患者尚未反馈，结案后若异议将自动重开”。
  - `PAT-05`（**决策 3 落地 — 批量开放可选解除单份锁 + 详情不重置策略**）：
    - `backend/service/access_policy_service.go` & `access_policy_controller.go`: `BatchSetAccessPolicy` 新增可选入参 `unlock_private_records: bool`（默认 `false`），返回 `{ skipped_private_count, unlocked_private_count }`；前端 `PatientRecordsView.vue` 批量弹窗默认**不勾选**“同时解除已单独锁定的 `PRIVATE`/专属限制病历（共 X 份）”，勾选时二次确认，未勾选时如实提示跳过份数；同时 `GetRecordByID` 为患者回填 6 个共享字段。
  - `PAT-04`：撤销 `AUTH_EMG*` 联动终止 24h 破窗随访；批量破窗通知合并与整批投诉支持。
  - `PAT-06`：`CreateAuthorization` 强校验目标存在/正常/非技师与有效时间窗，前端统一传 `days` 避开时钟偏差；患者下拉过滤停用医院与非正常医生。
  - `PAT-07`：`AuthManagerView.vue` 修复 `success_count || count` -> `?? 0` 并展示部分失败明细；`FindPendingRequestsByPatient` 过滤已过期申请。
  - `PAT-08`：区分渲染 `REVOKE_PENDING`/`REVOKE_FAILED` 并开放重试与一键撤全按钮；过期授权按 `end_time <= now` 识别并由后台任务同步状态。
  - `PAT-09`：患者健康档案支持三态链上徽章、查看/下载附件、单份防篡改核验，并开放患者“谁访问过我的数据”审计轨迹视图（接入已有 `GET /api/v1/audit-logs`）。
  - `SUP-01` / `SUP-03` / `SUP-04`：`EmergencyAuditView.vue` 补齐 `'PENDING_AUDIT'` 过滤、复权下拉仅列 `RESTRICTED`、后端持久化并上链复权 `comment`；`OverviewView.vue` 修复 `block_no`/`business_id`/`business_type` 字段绑定。
  - `TECH-03`：`GET /api/v1/exam-orders` 对临床医生按本人/经 `AccessEngine` 放行过滤，对 `technician` 按最小知情原则脱敏非必要全量初诊依据。

### P1-Batch 3：会话状态同步、停用踢出、预设头像与全局 AI 助手修复（6 项：`G-02` ~ `G-07`）
- **前置条件**：P0-B1/B3 全绿。
- **核心改动模块与目标**：
  - `G-02`：账号停用返回明确错误码触发前端自动清理会话跳转登录；放行 `/auth/logout` 令牌拉黑；监管裁决 `DISABLED` 同步 `sse.Default.DisconnectUser`。
  - `G-03`：8 款内置预设头像栅格化 PNG/WebP 化并对齐上传上限。
  - `G-04`：`MainLayout.vue` 初始化调用 `getMeApi()` 刷新 `auth.user` 消除状态漂移。
  - `G-05`：`/login?force_login=1` 切号先注销清理旧会话/草稿；`workspaceTabs` LRU 淘汰执行 `onClose?.()` 并修复 Pinia 单例闭包。
  - `G-06` / `G-07`：补齐 AI 紧急事件查询 Tool 与规则引擎意图、修正 `VITE_AI_BASE_URL` 路径、AI 请求独立 Axios 实例不误踢主会话、统一演示模式 `must_change_pwd` 在 `/auth/login` 与 `/auth/profile` 的一致性。

### P1-Batch 4：系统管理员用户/医院治理闭环与路由守卫修复（4 项：`ADM-02` ~ `ADM-05`）
- **前置条件**：P0-B1/B3 全绿。
- **核心改动模块与目标**：
  - `ADM-02`：创建非医生/非技师账号时前后端强制清零 `hospital_id=0, department_id=0`；`ListExamOrders` 为 `patient` 独立查询不附带 `hospital_id` 过滤。
  - `ADM-03`：`CreateUser` 补齐院科归属与 `id_card`/`phone` 去重校验，前端 0 科室医院不回落全网科室；新增管理员编辑用户院科职称（`PUT /system/users/:id`）与人工解除登录锁（`POST /system/users/:id/unlock`）能力（同步更新 `tests/golden/routes.txt`）。
  - `ADM-04`（**遵守红线 3**）：停用医院（`status = 0`）仅拦截 `CreateEncounterInitial`、`UploadRecord`、`ProcessExamOrder`、`CompleteExamOrder` 等业务写/接单/调阅操作，**允许该院用户继续登录查看个人中心与停用提示**。
  - `ADM-05`：`OverviewView.vue` 仅对 `supervisor` 开放“紧急访问”KPI 卡片跳转，消除 `admin` 误点回弹 `/admin/users`。

---

## P2 阶段骨架：审计不可抵赖、链码补偿契约、数据保真与种子统一（3 个小批次，14 项问题）

### P2-Batch 1：审计不可抵赖、防篡改与 `tamper_tool` v2、链码补偿与统计保真（5 项：`SUP-05` ~ `SUP-09`）
- **核心改动模块**：
  - `SUP-05`：诊疗 4 阶段（初诊/领单/回传/终诊）补齐成功审计；`Verify`/`SimulateTamper`/`Restore` 传入真实 `callerID` 消除 `userID = 0`。
  - `SUP-06`：`ListAuditLogs` 与 `VerifyView` 改造为服务端分页/搜索，清除死选项 `GRANT`、补全 `INTERCEPTED` 映射与审计跳转核验联动。
  - `SUP-07`：禁对未归档病历模拟篡改；区分 `TAMPERED` 与 `IPFS/Fabric 离线`（修 `medical_controller.go:798` `||` -> `&&`）；对齐取证 PDF 提示；`tamper_tool/server.py` 升级 v2 哈希并删除危险的 `ORIGINAL_RECORD_1` 兜底覆盖。
  - `SUP-08`：修复 `GetHistory` 误用 `AuditID`、修复 `REVOKE_AUTH` 收敛按 `business_type` 过滤、修复 `EnsureBaselineLedgerAnchored` 跳过空 CID、补全 `supervisor_id`/`expire_time`、补偿队列按实体保序与审计丢弃兜底对账。
  - `SUP-09`：`AuditEvent` 禁止 `CLOSED_APPROVED` 携带封禁惩戒；仅患者真正 `OBJECTED` 生成异议对比卡并对患者脱敏内部提示；校准大屏区块高度、漏斗、热力图与事件流口径。

### P2-Batch 2：医生/医技操作细节与数据保真打磨（4 项：`DOC-14` ~ `DOC-16` + `TECH-05`）
- **核心改动模块**：
  - `DOC-14`：跨院表格以 `has_access` 为第一判据，修复 `"【未取得患者授权】"` 占位符真值误判与未脱敏 `onset_time`/`duration`。
  - `DOC-15`：统一破窗说明 `TrimSpace` 与字数门槛，对齐 `emergency_reason` 危重枚举与预筛规则。
  - `DOC-16`：动态加载 DB 科室字典恢复 DD-02 同科协同；将 `soap_content` 纳入归档 PDF 与移除粗暴硬编码病因；接通 AI 诊断“引用至草稿”并脱敏档案号；修正密钥解锁 30 天上限/未设密钥提示/自动核销待审单；修复空体征字符串、`only_cross_accessed+patient_id` 串人、主文件 `files[last]` 显示、空白 `exam_items` 与 409 下载新开裸 JSON 页。
  - `TECH-05`：医技工作台接入 `ProcessExamOrder` 领单 CAS 锁定，对齐前后端附件后缀白名单（含 DICOM/移除未支持的 `.webp/.gif`）。

### P2-Batch 3：通知中心、密钥/资料校验、管理员防误操作与种子/Schema 终极统一（5 项：`PAT-10` + `G-08` + `G-09` + `ADM-06` + `ADM-07`）
- **核心改动模块**：
  - `PAT-10`：统一 6 位密钥前后端校验、保留 `has_medical_key`、后端限 `patient` 调用、补齐 `key_unlock*` SSE 处理与审批后红点实时刷新、紧急知情页展示 `audit_comment` 与准确区分 `PENDING_AUDIT`。
  - `G-08` / `G-09`：通知中心持久化已读/去重/全角色聚合与修复 `#0` 文案；登录支持 `username OR user_no`（或统一提示）、非患者免强制身份证、密码策略按 rune 计数。
  - `ADM-06` / `ADM-07`：`UpdateUserStatus` 禁自限/禁停最后管理员/仅医生允许 `RESTRICTED`/检查 DB 错误；用户列表服务端分页与真实 `has_medical_key`/`hospital_no` 展示；编写迁移对齐 `audit_logs.result VARCHAR(32)`、缺失列、4 名跨院错配科室医生与种子/文档真源统一（同时严守红线 1：`REC20250501001~003` 验真全绿 + `123456` 登录可用）。
