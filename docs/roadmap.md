# 路线图

这份文档回答：当前阶段（阶段 14：架构矫正、演进解封与旗舰工业交付）的每一行拆成哪几项，改哪里，怎样验收。
整体阶段目标与门槛见 [plan](plan.md)，永久公理与可演进实现边界见 [intent](intent.md)。

## 规矩

- **总原则**：不全面重写，不预建分布式系统，不增加无实际价值的抽象层；统一业务规律，解耦物理实现。
- **一项一次提交**：先写能跑的验收（内核不变量 `K87+`、纪元迁移测试或 `trunk` 步骤），再改代码；做完删掉本文件对应细目，整行做完删掉 [plan](plan.md) 对应行。
- **同提交同步契约与文档**：改宿主类型后跑 `make contract`；改了文档记载的行为同一提交更新归属文档（[architecture](architecture.md)、[domain](domain.md)、[backend](backend.md)、[frontend](frontend.md)、[ux](ux.md)、[glossary](glossary.md)）。
- **独立差异审查**：触及 `kernel/`、存储格式与纪元迁移、接受路径、授权或包协议的提交，推送前必须启动无上下文子 Agent 审查代码差异并回答三问（改的函数还有谁在用；外部程序/PostgreSQL 有无真实运行记录；同类问题别处还有没有），结论写入提交信息“检查”节。

## 当前队列：阶段 14 分波细目

按依赖与风险由内向外分五波推进；第 1 波为最高优先级（P0 · 立即处理）。

### 第 1 波（P0）：数值体系全链路矫正与 `FormatEpoch 1 → 2` 升维

目标：根除 `decimal` 编译为 `float64` 及 `Comparable()` / `sql_projection` 借道浮点数的精度隐患，确立五类数值语义（`integer` / `decimal` / `float` / `money` / `quantity`）。

- [ ] **1.1 精确十进制基础值类型与 `float` 类型分流**
  - 位置：`capabilities/server/kernel/values/`、`capabilities/server/platform/value_type.go`、`capabilities/server/services/ontology/compile.go`、`transaction_definition.go`、`protocol.go`。
  - 改动：引入确定性精确十进制表示（`Decimal`），将字段类型 `"decimal"` 从 `float64` 切换为精确十进制；新增显式 `"float"` 字段类型承载近似测量与科学计算（`float64`）；核对 JSON 规范化（`AppendCanonicalJSON`）与传输契约（`kernel/transport`、`make contract`）。
  - 验收：单元与属性测试覆盖高位数十进制、$0.1+0.2=0.3$、税率连乘及 `> 2^{53}$ 大整数零精度损失。
- [ ] **1.2 `Expr`、`Comparable`、窗口下推与 `sql_projection` 去浮点化**
  - 位置：`expr/{value,row}.go`、`kernel/records/`（`record_collections`、`record_domain`、`record_pushdown`、`sql_projection`）、`postgres_window_pushdown.go`、`record_transfer.go`、`values.ts`。
  - 改动：`Comparable()` 对 `integer`、`decimal`、`money`、`quantity` 实现精确全序比较与有理数交叉相乘，严禁转 `float64`。
  - 投影与传输：`sql_projection.go` 将 `integer` 直读为 `int64`、`decimal` 与 `money` 数值列映射为 PostgreSQL `numeric`，仅 `float` 映射 `double precision`；列表下推与导入导出保持精确字面量。
  - 验收：新增 `TestInvariantK87NumericSemanticsExactnessAcrossEvalComparePushdownAndProjection`（内存 + PostgreSQL 严格一致）。
- [ ] **1.3 格式纪元 `FormatEpoch 1 → 2` 步进迁移与 24 个官方包核验**
  - 位置：`capabilities/server/kernel/store/{postgres.go,migration_1_2.go,migration_1_2_test.go,backup.go,workspace_archive.go}`、官方包契约核对。
  - 改动：若精确十进制规范化表示改变历史接受条目或快照表达，推进 `FormatEpoch = 2` 并实现 `Migrations[1]` 无损确定性转换（含工作区导出包跨纪元导入升级）；对阶段 13 位姿/传感器近似字段按语义审阅区分 `float` 与 `decimal`。
  - 验收：`make check`（`check-epoch` 核验 1 个注册迁移及真实纪元 1 条目升级测试）、`make packages` 24 包全绿、`make test-pg RUN='K1|K78|K79|K87'` 通过。

### 第 2 波（P1）：产品包受治理业务迁移机制

目标：让产品版本升级从“只拦截不兼容变更”升级为“可声明、可审阅、可作为接受事实执行并可恢复的在途业务迁移”。

- [ ] **2.1 包迁移声明契约与 `cmd/pkg check` 静态校验**
  - 位置：`capabilities/server/kernel/protocol/`、`capabilities/server/services/devops/packages/`、`capabilities/server/cmd/pkg/`。
  - 改动：定义版本间迁移声明（字段重命名/确定性表达式转换、生命周期旧状态到新状态映射、在途工作项/审批/自动化挂起或改绑规则）；`pkg check` 校验迁移表达式确定性、类型闭合及无未处置孤儿状态。
- [ ] **2.2 升级审阅预览、接受日志落盘执行与失败恢复（`K88`）**
  - 位置：`capabilities/server/services/devops/`、`capabilities/server/services/resources/`、`frontend/src/pages/`（审阅对话框迁移影响展示）。
  - 改动：升级审阅列出受影响存量记录数、状态迁移映射表与在途任务处置预案；批准后迁移批次作为正式 `accepted-result` 执行（保留历史溯源、不篡改旧日志、失败停在确定性检查点可重试或回退），完成后旧废弃字段与旧状态可安全退役。
  - 验收：新增 `TestInvariantK88PackageBusinessMigrationTransformsRecordsStatesAndInFlightWork` 与 `make trunk SPEC=package-upgrade` 在途业务迁移端到端用例。

### 第 3 波（P1）：统一界面运行时与受隔离专业视图开放

目标：把 Astryx 定位为默认设计体系而非物理边界，开放受控的第三方代码式专业视图。

- [ ] **3.1 专业视图制品协议与沙箱运行时桥接（`K89`）**
  - 位置：`capabilities/server/services/apps/`、`capabilities/server/cmd/pkg/`、`frontend/src/host/`、`frontend/src/pages/`。
  - 改动：允许产品包打包经内容寻址摘要锁定的专业视图模块，在严格 CSP 与沙箱边界内挂载到列表布局、记录页签或画布入口；只通过宿主受控通道注入当前会话授权读取、动作提交（含 `ask` 先问与修订冲突处理）、实时订阅（`/v1/changes` 与 `/v1/observations/stream`）、语言与亮暗主题令牌，拦截一切绕过宿主的私自写操作与外连。
  - 验收：新增 `TestInvariantK89SandboxedCustomViewArtifactCSPAndAuthorizedRuntimeBridge` 及 `make trunk` 专业工业视图（如工艺路线/排程画布或空间地图）交互与越权拦截验收。

### 第 4 波（P1）：权威域边界守卫与受治理分析投影加固

目标：消除包生态对单锁/单表的隐式耦合，夯实百万行级分析消费基础。

- [ ] **4.1 权威域显式声明与跨权威同步写依赖静态守卫**
  - 位置：`capabilities/server/cmd/pkg/`、`capabilities/server/services/ontology/`。
  - 改动：明确包与对象的交易权威域归属；放行跨包本体关联读取与 `live` 派生读取，指名拦截未经版本化能力契约（`request.deferred` / 事实回传）的跨权威域同步事务写耦合。
- [ ] **4.2 受治理分析投影位点持久化、精确列与容量基准（`K90`）**
  - 位置：`capabilities/server/kernel/records/sql_projection.go`、`capabilities/server/kernel/store/`。
  - 改动：为 `sql_projection` 增加持久化消费位点、崩溃后续传与一键全量重建，确保受保护标记列与历史敏感值严格剥离、精确 `numeric` 列与权威账本汇总零误差；执行百万行级记录与高冲突写入容量测试，摸清真实单 `Lane` 与投影吞吐边界。
  - 验收：新增 `TestInvariantK90GovernedAnalyticalProjectionCheckpointRebuildAndExactAggregation` 及百万行容量实测报告。

### 第 5 波（P0）：旗舰工业场景与脱离创始人独立交付验收

- [ ] **5.1 旗舰工业包全链路独立交付门槛（`stage14-industrial-gate`）**
  - 位置：独立 `platform-packages` 旗舰工业包与 `frontend/e2e/` 门槛用例。
  - 改动与验收：在不修改任何 Platform 内核与前端源码的前提下，仅使用公开包工具链、WASM 沙箱函数、专业视图契约与包业务迁移契约，完成一个含精确十进制计量 BOM/损耗、排程求解提案、专业交互画布的工业包开发、安装、客户扩展定制，以及携带在途工单从 `v1` 升级迁移至 `v2` 的端到端验收。

## 承重守则

- **统一的是规律，不是实现**：任何改动先问属于永久公理还是可替换实现（[intent](intent.md) D1–D8）；严禁把临时物理限制写进公开包协议。
- **计算可以开放，权威必须受控**：WASM、连接器、受管服务与专业视图均不得产生绕过 `POST /v1/submissions` 的第二条权威写入路径。
- **历史事实不可变，未来行为可演进**：不就地覆写已接受日志；存储格式升维走 `Migrations`，企业业务演进走包级受治理迁移事实。
