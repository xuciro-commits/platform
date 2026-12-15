# AGENTS.md

息壤（Xirang，由许强个人主导研发，形而科技 Xinger 为筹备中的品牌）是免费使用、开放扩展的业务应用平台：声明业务对象即得可用应用，行业知识封装为可安装、可升级、可迁移的产品包。
终极方向：**内核收敛、边界稳定、外围开放**。本文件每次会话加载；其余文档按下表按需只读相关小节。代码与文档冲突时改代码。

## 开工前

1. 看 `git status` 与 diff。保留他人改动，只提交自己的路径；无冲突继续，有重叠先隔离，无法安全隔离才停。
2. 读 [plan](docs/plan.md) 与 [roadmap](docs/roadmap.md)，取当前阶段的下一项；一次一项。
3. 读该项涉及的文档小节、实现与调用方；遇到重要未知先提可证伪假设，再用代码或实测核对。

## 何时读什么

| 任务涉及 | 读 |
|---|---|
| 做什么、先后、什么先不碰 | [plan](docs/plan.md) |
| 当前阶段每一行的细目、分波与验收 | [roadmap](docs/roadmap.md) |
| 终极方向、永久公理与可演进实现边界（D1–D8） | [intent](docs/intent.md)（产品真值见 [PRODUCT.md](PRODUCT.md)） |
| 写入、读取、发布、权威域边界、版本与纪元、三层开放 | [architecture](docs/architecture.md) |
| 资源、五类数值语义、对象、动作、权限、产品包与业务迁移 | [domain](docs/domain.md) |
| Go 包边界、并发、数值与投影约束、内核不变量 | [backend](docs/backend.md) |
| 界面三层、Astryx 默认体系、受隔离专业视图契约 | [frontend](docs/frontend.md) |
| 导航、四种页面、保存模型、文字 | [ux](docs/ux.md) |
| 观感、数据显示、禁止项 | [design](docs/design.md)（令牌见 [DESIGN.md](DESIGN.md)） |
| 命名与翻译 | [glossary](docs/glossary.md) |
| 三档验收、文档规矩、权限表、完成判据 | [docs/README](docs/README.md) |

改默认界面之前用技能 `platform-design`（设计打磨配合 `impeccable`，读 [PRODUCT.md](PRODUCT.md) 与 [DESIGN.md](DESIGN.md)）。

## 工程规则

方向（区分永久公理与当前实现，不把现阶段实现焊死进业务契约）：

- 守住八条公理（[intent](docs/intent.md) D1–D8）：统一权威提交、统一语义与数值正确、内核收敛与计算开放、统一交付与业务迁移、统一授权、AI 受控调用、历史可追溯、统一界面运行时。
- 数值语义硬边界：`integer`（精确整数）、`decimal`（精确十进制）、`float`（近似测量与科学计算）、`money`（精确金额加币种）、`quantity`（物理量纲与有理数换算）全链路分离；严禁在编译、Expr、比较排序（`Comparable`）、下推或分析投影中将精确数值降级为 `float64`。
- 权威边界与计算开放：保留单 `Lane`，允许跨包本体关联读取，禁止未经契约声明的跨交易权威域同步写依赖；平台内核零行业代码、不无限膨胀 DSL，复杂行业算法走 WASM、连接器或受管服务产出提案回唯一入口提交。
- 界面统一与表达开放：唯一前端 `frontend/`；常规页面由类型经 Astryx 官方模板改造生成，复杂工业交互走受隔离的专业视图扩展契约，共享 `src/host/` 授权读取、动作运行器与实时订阅。
- 只做 plan 当前阶段的行，按 roadmap 细目推进；不全面重写、不预建分布式系统、不造无实际价值的抽象层。

代码：

- 先读实现与调用方，从根因解决；删除被替换的旧路径；最小完整改动，不为单一实现造空泛接口，不留未授权的死兼容分支。
- 校验只在信任边界；边界内信任类型与不变量，不吞错误换默认值。
- 权威状态的新写入（含产品包业务迁移事实）只经接受结果；跨权威域协作走版本化能力契约与补偿，不做跨权威同步事务。
- 租户扩展（WASM 函数、专业视图、受管服务）只经受控编译、沙箱隔离执行与版本化制品交付。
- 只在必要时写解释非显然不变量、并发约束与兼容边界的注释；界面保留英文与简体中文，业务数据不翻译。

内核与纪元（`capabilities/server/kernel/**`、存储格式、接受路径、授权路径）：

- 不改语义的改动单独提交，标题范围写“内核”，定点跑相关 `make test RUN=K…`。
- 改内核语义、授权决定、协议版本或推进 `FormatEpoch` 须经负责人明确授权；`FrozenEpoch = 1` 为历史可读下界，每次推进 `FormatEpoch` 必须同步提供 `migration_<n>_<n+1>.go` 及真实旧条目升级测试，不就地篡改历史字节，也不为机械保旧纪元保留错误语义。
- 严禁绕开内核直接写存储；分析投影与缓存必须可从接受结果重建，不产生第二份权威事实。

安全、数据与整洁：

- 不提交凭据，不读取或打印 `.build/local/` 账号密码；保留现有数据卷、密钥与他人未提交改动，未运行的检查绝不报通过。
- 未经负责人决定不新建文档；`docs/` 只留地图内 11 份文件，进度在 plan，细目在 roadmap，做完即删，不入库评审报告与过程草稿。
- 代码改变文档记载的行为时同一提交改文档；不留 `scratch` 临时文件与空壳代码；绝不篡改检查脚本绕过门禁。

## 命令

| 用途 | 命令 |
|---|---|
| 前端 / 夹具宿主 | `pnpm --dir frontend dev`（:8496） / `make frontend-host`（临时 PG :18511，星河科技） |
| 整套本地运行 | `make local`（入口 http://localhost:8495；宿主日志 `.build/dev/platform-api.log`） |
| 快速 / 集成检查 | `make fast`（钩子自动，`<1s`） / `make check`（Go、边界形状、包、契约、文档、纪元、空白、残留） |
| 前端 / 契约 / 包 | `make check-frontend` / `make contract`（改宿主类型后） / `make packages`（只读试装校验） |
| 秒级 / 定点不变量 | `make test-fast`（Small `<=1s`） / `make test RUN=K13`（或 `make test-pg RUN=K13`） |
| 主干 / 发版验收 | `make trunk SPEC=crm`（`make trunk-changed`） / 发版前 `make verify`（全量 `test-pg` + 严格 `trunk`） |

遵循 [三档验收](docs/README.md#三档验收) 与 [Trunk 八问](docs/README.md#trunk-用例准入与精简)。同一改动不重复跑已过检查；发版须核对同一提交的 CI 与本地 `make verify` 证据再打 Tag。

## 工作方式与易错点

- 分波并行时各用独立 worktree，按 [原子循环](docs/README.md#内环原子循环)（内环 `<=10s`）与性能双层循环推进；内核/接受路径/包协议改动推送前须做无上下文子 Agent 差异三问审查并写入提交信息“检查”节。
- 只暂存自己的路径（禁用 `git add -A` / `git commit -a`）；中文提交信息须含 `范围与行为变化`、`检查` 与当前 AI 的 `Co-Authored-By`。
- 汇报只说三件事：现在能做什么（附地址）、什么没做或没核对、要负责人决定什么。
- zsh 中用 `command ls`，通配符加引号；长命令加超时，`GOTOOLCHAIN=auto`，`GOPROXY=https://goproxy.cn,direct`；刷新 Astryx 文档只用 `pnpm --dir frontend astryx init --agent-docs-path AGENTS.md`；动前后端前先读 [backend](docs/backend.md) / [frontend](docs/frontend.md) 易错点。
