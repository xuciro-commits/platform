# AGENTS.md

息壤（Xirang，由许强主导研发，著作权归属见 [COPYRIGHT](COPYRIGHT)；形而科技 Xinger 为筹备企业品牌）是免费使用、开放扩展的企业业务运行时：声明业务对象即得可用应用，行业知识封装为可安装、可升级、可受治理迁移的产品包。
终极方向：**内核收敛、边界稳定、外围开放**。本文件每次会话自动加载；其余文档按下表按需只读相关小节。代码与规范冲突时改代码。

## 项目全景与双仓四层版图

- **三层品牌硬边界**：企业品牌 **形而科技 / Xinger**、核心产品 **息壤 / Xirang**（底层协议与环境变量 `platform.*` / `Platform-Tenant` 保持兼容稳定）、客户独立工作区。形而以零号租户原生运行 `corporate`（工商税务证照商标主数据）与 `portal`（形而/息壤双品牌门户）；严禁混用品牌层级，严禁编造外部付费客户背书或未定价格。
- **双仓正交分工**：本仓 `platform` 承载权威内核（`capabilities/server/`）、受管边缘与实时进程（`capabilities/{field,voice}/`）、唯一前端运行时（`frontend/`）与跨层契约（`contract/`）；同级 `platform-packages` 承载四层生态——主数据包（`corporate`/`party`/`item-master`/`uom`/`geo`）、能力契约包（`stock-`/`gl-`/`plan-`/`lead-`/`messaging-contract`/`call`）、通用企业与门户包（14 款）、净室旗舰工业包（`discrete-manufacturing`）。平台内核严禁混入单一行业特判。

## 开工前

1. 看 `git status` 与 diff。保留他人改动，只暂存和提交自己的路径；无冲突继续，有重叠先隔离，无法安全隔离才停。
2. 读 [plan](docs/plan.md) 与 [roadmap](docs/roadmap.md)，取当前阶段的下一项；一次一项。
3. 读该项涉及的文档小节、实现与调用方；遇到重要未知先提可证伪假设，再用代码或实测核对。

## 何时读什么

| 任务涉及 | 读 |
|---|---|
| 做什么、先后、什么先不碰 | [plan](docs/plan.md) |
| 当前阶段每一行的细目、分波与验收 | [roadmap](docs/roadmap.md) |
| 终极方向、永久公理与可演进实现边界（D1–D8） | [intent](docs/intent.md)（产品与品牌真值见 [PRODUCT.md](PRODUCT.md)） |
| 写入、读取、发布、权威域边界、版本与纪元、三层开放 | [architecture](docs/architecture.md) |
| 资源、五类数值语义、对象、动作、权限、产品包与业务迁移 | [domain](docs/domain.md) |
| 物理世界设备连接、边缘采集、能力契约与受控执行（息壤·经纬） | [field/DESIGN](capabilities/field/DESIGN.md) |
| 实时语音媒体、设备排他租约与会话桥接 | [voice/DESIGN](capabilities/voice/DESIGN.md) |
| Go 包边界、并发、数值与投影约束、内核不变量 | [backend](docs/backend.md) |
| 界面三层、Astryx 默认体系、受隔离专业视图契约 | [frontend](docs/frontend.md) |
| 导航、四种页面、保存模型、文字 | [ux](docs/ux.md) |
| 观感、数据显示、禁止项 | [design](docs/design.md)（令牌见 [DESIGN.md](DESIGN.md)） |
| 命名与翻译 / 三档验收、文档规矩、权限表、完成判据 | [glossary](docs/glossary.md) / [docs/README](docs/README.md) |

改默认界面之前用技能 `platform-design`（设计打磨配合 `impeccable`，读 [PRODUCT.md](PRODUCT.md) 与 [DESIGN.md](DESIGN.md)）。

## 核心公理与系统大脑边界

区分永久公理与可替换实现，不把临时物理限制焊死进公开包契约：

- **八条公理（[intent](docs/intent.md) D1–D8）**：唯一权威提交（`POST /v1/submissions`，含 `K88` 包受治理业务迁移事实，无第二账本）、统一语义与数值正确、内核收敛与计算开放、统一交付与演进、唯一授权决定点（D5，含分析投影标记剥离）、AI 受控调用（`/mcp` + `ask`）、历史不可变与确定性重放、统一界面运行时。
- **五类精确数值硬边界（`K87`）**：`integer`、`decimal`、`float`、`money`、`quantity`（物理量纲与有理数换算）全链路分离；严禁在编译、Expr、`Comparable` 比较排序、SQL 下推、分析投影（`K90`）或前端重算中把精确数值降级为 `float64`。
- **单 `Lane` 权威域与三层开放**：允许跨包本体关联读取，禁止未经契约声明的跨交易权威域同步写耦合；不为行业特判膨胀 `expr` DSL，复杂算法走 WASM、连接器或受管服务产出类型化提案；常规页面由 Astryx 默认生成，工业专有交互走摘要锁定的专业视图沙箱（`K89`），共享 `src/host/` 读取、动作与订阅；OLAP 走车道外可重建分析投影（`K90`）。

## 肌肉皮肤双速架构（物理设备与现场连接红线）

`Lane` 是系统大脑（只为业务决定、交接、守恒过账与追溯付持久化成本）；工业秤、扫码枪、PLC、传感器、条码机与语音终端是附着在大脑上的肌肉与皮肤。10–1000 Hz 高频过程采样严禁逐点进 `Lane`，必须走“边缘常量空间提取单次**作业证据**经 `/v1/submissions` 记账 + 降采样**显示快照**进 `services/data`（`K84–K86`）车道外有界观测流实时显示”的双速路径，并死守五条产品红线：

1. **单一设备与观测底座**：工位配对、零点/砝码校准与 `[from, until)` 时态换绑统一归共享底座，跨仓储、制造、质检复用；严禁在业务包（如 `inventory`）内各自重复造硬件台账。
2. **版本化能力契约解耦**：业务包只经 `measure.mass/1`、`label.print/1` 等能力契约声明需求并消费核验证据；严禁边缘端硬编码具体业务动作名或强塞底层硬件字段污染业务单据。
3. **可插拔驱动与内置虚拟仿真器**：拒绝封闭 `switch` 硬编码；平台内置通用协议与免真机虚拟仿真驱动（支撑售前演示、试用与故障注入），支持硬件伙伴零平台源码修改独立交付外部驱动插件。
4. **常驻 3 分钟扫码配对**：生产边缘端须为上电常驻、工作台短码/扫码自助配对、硬件长连接保活、自动领单与断网后台静默补交服务；手写 JSON、单据 `revision` 与令牌仅限离线回归演练。
5. **并发租约与检修硬锁死**：下行物理执行强制校验工位设备排他租约（`Lease`）与现场检修硬锁死（Local Lockout）；过去发生的事实可补交，失效的物理动作绝不排队补发，结果未知转人工实物核验。

## 代码、内核与竣工 12 维度纪律

- **先读后写与根因收敛**：只做 plan 当前阶段的行，按 roadmap 细目推进；不全面重写、不预建分布式系统、不造空泛接口，删除被替换的旧路径。校验只在信任边界，不吞错误换默认值；只写解释非显然不变量与并发边界的注释。
- **内核与纪元（`capabilities/server/kernel/**`、存储格式、接受与授权路径）**：不改语义的改动单独提交（标题写“内核”，定点跑 `make test RUN=K…`）；改内核语义、授权、包协议或推进 `FormatEpoch`（`FrozenEpoch = 1` 下界，当前 `FormatEpoch = 2`）须经负责人明确授权，并同步提供 `migration_<n>_<n+1>.go` 与真实旧日志升级测试。
- **真实角色视角与竣工 12 维度清扫**：严禁把内部 UUID、单据修订号、寄存器地址或访问令牌暴露给一线操作员。交付前必做 12 维度清扫：① 纯 Astryx 组件与令牌（零裸 HTML/硬编码色号）；② 首屏密度（禁空壳页）；③ 占位符清零（无假数据/TODO）；④ 无头代码端到端接线；⑤ 孤儿代码、死资源与废弃 i18n 键删除；⑥ 英汉双语（`t()` + `zh-CN`）完整无混排（业务数据不翻译）；⑦ 精确数值零浮点降级；⑧ 权限与权威域写守卫；⑨ 契约（`make contract`）与归属文档同提交同步；⑩ 断网/异常/空态闭环；⑪ 种子与迁移幂等；⑫ 真实 PG + 浏览器实证核验。
- **安全与整洁**：不提交凭据，不读取或打印 `.build/local/` 账号密码；保留现有数据卷、密钥与他人未提交改动；未经负责人决定不新建文档（`docs/` 只留地图内 11 份文件，做完即从 plan/roadmap 删细目，不入库评审草稿）；不留 `scratch` 临时文件，绝不篡改检查脚本绕过门禁。

## 命令

| 用途 | 命令 |
|---|---|
| 前端 / 夹具宿主 | `pnpm --dir frontend dev`（:8496） / `make frontend-host`（临时 PG :18511，星河科技） |
| 整套本地运行 | `make local`（入口 http://localhost:8495；宿主日志 `.build/dev/platform-api.log`） |
| 快速 / 集成检查 | `make fast`（钩子自动，`<1s`） / `make check`（Go、边界形状、包、契约、文档、纪元、空白、残留） |
| 前端 / 契约 / 包 | `make check-frontend` / `make contract`（改宿主类型后） / `make packages`（只读试装校验） |
| 秒级 / 定点不变量 | `make test-fast`（Small `<=1s`） / `make test RUN=K13`（或 `make test-pg RUN=K13`） |
| 现场 / 主干 / 发版验收 | `make test-field` / `make trunk SPEC=crm`（`make trunk-changed`、`make field-gate`） / 发版前 `make verify` |

遵循 [三档验收](docs/README.md#三档验收) 与 [Trunk 八问](docs/README.md#trunk-用例准入与精简)。同一改动不重复跑已过检查；发版须核对同一提交的 CI 与本地 `make verify` 证据再打 Tag。

## 工作方式与易错点

- 分波并行时各用独立 worktree，按 [原子循环](docs/README.md#内环原子循环)（内环 `<=10s`）与性能双层循环推进；内核/接受路径/包协议改动推送前须做无上下文子 Agent 差异三问审查并写入提交信息“检查”节。
- 只暂存自己的路径（禁用 `git add -A` / `git commit -a`）；中文提交信息须含 `范围与行为变化`、`检查` 与当前 AI 的 `Co-Authored-By`，未运行的检查绝不报通过。
- 汇报只说三件事：现在能做什么（附地址）、什么没做或没核对、要负责人决定什么。
- zsh 中用 `command ls`，通配符加引号；长命令加超时，`GOTOOLCHAIN=auto`，`GOPROXY=https://goproxy.cn,direct`；刷新 Astryx 文档只用 `pnpm --dir frontend astryx init --agent-docs-path AGENTS.md`；动前后端前先读 [backend](docs/backend.md) / [frontend](docs/frontend.md) 易错点。
