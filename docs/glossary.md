# 术语表

一词一行。界面文案、文档与代码标识只用这里的词；新词先加到这里。

## 应用

应用按它承担的工作命名，中英文各一个名字，随界面语言显示。

| English | 中文 | 承担的工作 |
|---|---|---|
| Home | 主页 | 个人工作台与资源的位置 |
| Data | 数据 | 接入外部系统，加工成数据集，追溯来源 |
| Ontology | 本体 | 定义业务对象并浏览它们 |
| Logic | 逻辑 | 写计算与自动反应 |
| Apps | 应用 | 搭建业务界面 |
| AI | AI | 构建与评估智能体 |
| Delivery | 交付 | 打包、发布、安装与升级 |
| Operations | 运行 | 看系统在做什么 |
| Admin | 管理 | 管人、权限与工作区设置 |
| Host | 宿主 | 运维宿主 |
| Search | 搜索 | 外壳：统一搜索与命令 |
| Notifications | 通知 | 外壳：通知、工作项、审批请求 |
| Assist | 助手 | 外壳：作用于当前页面的助手 |

## 资源与概念

“归属”一栏是拥有它的应用，或讲它的那份文档。

| English | 中文 | 定义 | 归属 |
|---|---|---|---|
| Resource | 资源 | 有 RID、属于一个项目的定义 | domain |
| RID | RID | 资源的不可变标识 `ri.<service>.<tenant>.<kind>.<id>` | domain |
| API name | API 名 | 可被引用的稳定名 | domain |
| Record type | 记录类型 | 声明记录的字段、关系、生命周期与动作，在 Go SDK 中称为 `RecordType` | 本体 |
| Project | 项目 | 资源的容器与访问边界 | 主页 |
| Folder | 文件夹 | 项目内的组织层级 | 主页 |
| Managed project | 受管项目 | 安装产品后放置其资源的只读项目；名字即包里类型的前缀 | 交付 |
| Connection | 连接 | 外部系统的访问定义（地址与凭据引用） | 数据 |
| Data source | 数据源 | 从连接按计划或请求拉取行到对象 | 数据 |
| Listener | 监听器 | 接收外部系统入站调用的入口 | 数据 |
| Writeback | 回写 | 按已声明规则把结果发回外部系统 | 数据 |
| Xirang Meridian | 息壤·经纬 | 将现场感知与执行结果关联到业务作业的体系 | 架构 |
| Station | 工位 | 一项工作所在的固定或移动位置，独立于设备序列号 | 经纬 |
| Capability slot | 能力位 | 工位上一项明确用途，如收货净重 | 经纬 |
| Field operation | 现场作业 | 执行一次业务步骤，重传、复核与换机都不自动开启下一次 | 经纬 |
| Field evidence | 现场证据 | 能定位到作业、来源和时间的测量或执行结果 | 经纬 |
| Observation source | 观测源 | 按时间窗读取外部信号并形成业务观测 | 数据 |
| Matching rule | 匹配规则 | 判定不同来源的行是否指同一对象并选择取值 | 数据 |
| Sync | 同步 | 数据源列表的界面分组名 | 数据 |
| Stream | 流 | 流式数据源与观测源列表的界面分组名 | 数据 |
| Export | 导出 | 回写列表的界面分组名 | 数据 |
| Webhook | Webhook | 出站投递监控的界面分组名 | 数据 |
| Dataset | 数据集 | 带模式与版本的表 | 数据 |
| Transaction | 事务 | 数据集的一次写入，形成新版本 | 数据 |
| Media set | 媒体集 | 非结构化文件集合 | 数据 |
| Pipeline | 管道 | 数据集之间的确定性变换图 | 数据 |
| Build | 构建 | 管道的一次执行 | 数据 |
| Schedule | 调度 | 构建的时间计划 | 数据 |
| Ontology | 本体 | 对象类型及其关系与动作的总和 | 本体 |
| Object type | 对象类型 | 一类业务对象的定义 | 本体 |
| Object | 对象 | 对象类型的实例 | domain |
| Property | 属性 | 对象类型的字段 | 本体 |
| Shared property | 共享属性 | 跨类型复用的属性 | 本体 |
| Link type | 关系类型 | 两类对象之间的关系定义 | 本体 |
| Interface | 接口 | 多个对象类型共有的形状 | 本体 |
| Value type | 值类型 | 带约束的属性类型 | 本体 |
| Object type group | 对象类型组 | 浏览用的分组 | 本体 |
| Action type | 动作类型 | 一种受治理的对象变更的定义 | 本体 |
| Action | 动作 | 动作类型的一次执行 | domain |
| Import | 导入 | 把文件的行逐行交给对象类型的新建或编辑动作，先试算再写入 | domain |
| Parameter | 参数 | 动作或函数的输入 | 本体、逻辑 |
| Rule | 规则 | 动作产生编辑的步骤 | 本体 |
| Submission criteria | 提交条件 | 动作执行前必须满足的条件 | 本体 |
| Side effect | 副作用 | 动作接受后的通知或 webhook | 本体 |
| Edit | 编辑 | 动作产生的按属性的修改事实 | domain |
| Datasource | 数据源 | 支撑对象类型的数据集或管道输出 | 本体 |
| Function | 函数 | 无副作用的计算 | 逻辑 |
| Decision table | 决策表 | 表格形式的函数 | 逻辑 |
| Logic flow | 逻辑流 | 节点图形式的函数 | 逻辑 |
| Automation | 自动化 | 条件 → 效果 | 逻辑 |
| Module | 模块 | Workshop 中的多页面应用 | 应用 |
| Object view | 对象视图 | 为某个对象类型专门搭建的页面，替代默认的记录页 | 应用 |
| Widget | 组件 | 模块页面上的元素 | 应用 |
| Variable | 变量 | 模块中的值或对象集 | 应用 |
| Exploration | 探索 | 保存的对象查询 | 本体 |
| Object set | 对象集 | ObjectSet 读取代数的结果 | domain |
| Expression | 表达式 | Expr 语言的谓词或计算 | domain |
| Agent | 智能体 | 依据目标选择工具和提出行动的程序调用者；调用范围来自身份与委派，模型本身不授予权限 | AI |
| Retrieval source | 检索源 | 智能体可检索的文档与对象 | AI |
| Evaluation set | 评估集 | 智能体或函数的评测样例 | AI |
| Work item | 工作项 | 指派给成员或团队的任务或审批 | 通知 |
| Approval | 审批 | 带批准与驳回动作的工作项 | 通知 |
| Notification | 通知 | 投递给成员的消息 | 通知 |
| Branch | 分支 | main 之外的定义空间 | domain |
| Proposal | 合并提案 | 请求把分支合并到 main；尚未改变生效定义 | domain |
| Batch proposal | 批量提案 | 对一组记录拟做的变更及依据，须按当前状态核对后才可采纳；不同于合并提案 | domain |
| Working state | 工作状态 | 构建者个人尚未保存的编辑，别人看不到 | domain |
| Product | 产品 | 可交付的资源集合 | 交付 |
| Candidate | 候选 | 产品的待审阅快照；不指内核中未提交的决定 | 交付 |
| Product version | 产品版本 | 不可变的已发布候选 | 交付 |
| Test plan | 测试计划 | 发布前运行的业务测试 | 交付 |
| Installation | 安装 | 产品版本在租户中的实例 | 交付 |
| Extension | 扩展 | 客户在受管资源之上的资源 | domain |
| Lineage | 血缘 | 资源之间的数据来源关系 | 数据 |
| Preview marking | 预览标记 | 按当前保存的定义推导的生效标记，只用于展示 | domain |
| Protection | 保护标记 | 按执行使用的已接受定义与写出证据推导的标记，用于授权；内部称 Guard | domain |
| Impact | 影响 | 从一个资源出发可达的上游或下游资源与字段 | 数据 |
| Boundary | 边界 | 因深度、其他项目或无权而未展开的邻居计数 | 数据 |
| Run | 运行 | 同步、构建、自动化、函数、投递的一次执行记录 | 运行 |
| Member | 成员 | 租户中的主体 | 管理 |
| Team | 团队 | 成员集合 | 管理 |
| Organization unit | 组织单元 | 组织树的节点 | 管理 |
| Business role | 业务角色 | 授权动作与字段的角色 | 管理 |
| Project role | 项目角色 | Owner、Editor、Viewer、Discoverer | 主页 |
| Marking | 标记 | 强制访问控制 | 管理 |
| Clearance | 许可 | 获准某个标记 | 管理 |
| Row policy | 行策略 | 对象级可见性规则 | 本体 |
| Credential | 凭据 | 部署注入或托管的秘密；应用只存引用 | 管理 |
| Tenant | 租户 | 一个客户的隔离空间 | 宿主 |
| Template | 模板 | 生成模块或动作类型的预置起点 | 应用、本体 |
| Object list | 对象列表 | 保存的一组具体对象 | 本体 |
| Business concept | 业务概念 | 项目中对象类型与动作的业务视图 | 主页 |
| Connector | 连接器 | 连接的访问类型（数据库、REST、文件、消息）；也是能力实现的一种形态 | 数据 |
| Person | 人 | 组织里的一个人类；账号可以登录为某人 | 管理 |
| Facet | 附属对象 | 包用 `extends` 挂在下层名词（人、地点、当事人）上的一组自己的字段，经 `base` 一对一 | architecture |
| Application package | 应用包 | 一个业务场景的对象、动作、页面与流程；进应用轨 | architecture |
| Master data package | 主数据包 | 多个应用共用的名词与参考数据（当事人、区划、计量单位）；统一汇入主数据中心 | architecture |
| Capability package | 能力包 | 带能力契约或它的实现；入口只在声明了 `uses` 的应用里 | architecture |
| Extension package | 扩展包 | 只给一个应用加字段、动作、流程或视图；与客户扩展同一机制，随包交付 | architecture |
| Platform feature | 平台特性 | 每个类型都有、由界面运行时给的能力（评论、附件、打印预览）；不是包 | architecture |
| Ledger | 账本 | 记录是过账事实的类型：建后不可改，只能冲正；按键汇总成余额 | domain |
| Posting | 过账 | 新建一条账本事实；同一次接受里更新它的余额 | domain |
| Reversal | 冲正 | 系统动作 `reverse`：新建一条度量取反、指回原事实的事实，原事实标“已冲正” | domain |
| Balance | 余额 | 账本按声明的键与度量维护的只读对象；可按任意日期读，可由事实重建 | domain |
| Live value | 现算值 | 读穿别人记录的派生字段（`live`）：读取时按读者权限算，不存储 | domain |
| Provenance | 出处 | 一个数字由哪些记录组成：宿主给出的对象集定义，点开就是那些记录 | ux |
| Summary view | 汇总视图 | 列表的第五种布局：分组、度量、小计与期间；不是报表设计器 | ux |
| Note page | 说明页 | 只有标题与一段文字的菜单项，不对应对象 | ux |
| Tool surface | 工具面 | 由已发布的动作与可读类型生成的智能体工具；助手、外部 MCP 客户端与被委派的智能体共用 | architecture |
| Delegation | 委派 | 资源：什么发生时交给哪个智能体、以谁的名义、能调哪些动作 | architecture |
| Receipt | 运行回执 | 接单程序报告一轮的写入、提问与复查；不是外部系统已完成实物交付的凭证 | architecture |
| Dispatch | 派发 | 根据已接受的请求尝试外部动作。发出、收到答复和业务结算是不同阶段 | architecture |
| Unknown outcome | 结果待核实 | 不能证明外部动作成功或失败。在确认之前，不能把未知视为可重试的失败 | architecture |
| Ask-first | 先问 | 动作声明 `ask`：智能体调用时变成收件箱里的提问，成员批准后才执行 | architecture |
| Question | 提问 | 收件箱里带选项、原参数与推荐的事项（`work.question`）；回答只算第一次 | 通知 |
| Hops | 跳数 | 写入引起新事件的层数；超过 8 记下不派发 | architecture |
| Worker | 接单程序 | 只往外连、领任务、交回执的进程；替命令行智能体干活 | architecture |
| Usage | 用量 | 一个工作区用掉的记录、存储、写入与 AI 费用；由接受结果算出的读投影 | 运营 |
| Quota | 配额 | 一项用量的上限；软上限先问管理员，硬上限只拒新写入 | 运营 |
| Plan | 套餐 | 宿主运营给工作区的一组配额 | 运营 |
| Grace period | 宽限期 | 删除后能恢复的 30 天；期间不能登录、不能写，数据保留 | 运营 |
| Workspace export | 导出包 | 工作区的已接受日志、引用的包制品与带摘要的清单；不含凭据 | 运营 |
| Host operator | 宿主运营 | 管理全部租户的人：开通、暂停、套餐、告警 | 运营 |
| Contribution slot | 贡献位 | 界面上允许别的包放入口的位置：记录页动作菜单、“主数据”中心 | frontend |
| Marketplace | 市场 | 列出可安装的产品版本，按种类、行业与业务领域筛选 | 交付 |
| Package directory | 产品包目录 | 提供获批的固定版本及制品，由目录工作区管理 | 交付 |
| Package listing application | 上架申请 | 等待目录工作区决定是否上架的固定版本与原始文件 | 交付 |
| Domain | 业务领域 | 市场的分类标签（销售、人事、库存），不是能力 | 交付 |
| Runtime composition | 运行装配 | 部署选用哪个存储与 owner 模块、包按什么顺序装；不是租户的能力绑定 | architecture |
| Action group | 动作组 | 一组可整体停用的动作（`Action.Capability`）；不是能力 | backend |
| Capability contract | 能力契约 | 一项能力的带版本接口：动作、读取、事件、计量与一致性测试 | architecture |
| Implementation | 能力实现 | 实现某个能力契约的东西：声明式、连接器、沙箱代码或受管服务 | architecture |
| Binding | 绑定 | 租户选定由哪个实现提供某个能力契约 | 管理 |
| Managed service | 受管服务 | 宿主之外、经注册与探活接入的能力实现进程 | architecture |
| Activate | 激活 | 在产品所在租户中把某版本设为生效 | 交付 |
| Capability matrix | 能力矩阵 | 角色到动作与字段的授权总览 | 管理 |
| Independent builder | 独立构建者 | 直接被授予构建者角色、而非经项目角色获得的成员 | domain |
| Support access | 支持授权 | 成员开启的限时支持访问 | 管理 |
| Service | 服务 | 拥有一组资源类型或记录、对其写入作出决定的 Go 包 | backend |
| Submission | 提交 | 请求一次权威写入的协议消息 | architecture |
| Decision | 决定 | 服务对一次提交算出的待提交结果（编辑、意图或拒绝），带基准位置 | architecture |
| Accepted result | 接受结果 | 已封存、供应用和重放的决定，可能记载成功，也可能记载业务拒绝；不等同于目标已经办成 | architecture |
| Idempotency key | 幂等键 | 在规定范围内标识一次请求；同键同内容找原答案，不是货单号或业务唯一约束 | architecture |
| Expected revision | 预期修订 | 提交依据的对象版本；版本改变时须重新判断，不靠换幂等键解决 | architecture |
| Business key | 业务键 | 由业务界定的唯一身份，例如同一供应商在约定期间的送货单号 | domain |
| Replay | 重放 | 按顺序应用历史接受结果，不重新求解、决策或投递 | architecture |
| Observation | 观测 | 某来源、某时点的读数或信号；并不说明业务已认可 | 数据 |
| Job evidence | 作业证据 | 能关联具体操作、来源、时点与有效条件的核验材料，是否采纳由业务决定 | domain |
| Format epoch | 格式纪元 | 宿主当前写入的存储格式代际；自 `FrozenEpoch = 1` 起的旧纪元经注册迁移按步升级读入 | architecture |
| Float | 浮点数 | IEEE-754 近似数值类型，仅用于传感器测量与科学近似计算，不用于精确十进制业务与账本 | domain |
| Authority domain | 权威域 | 共享原子一致提交边界的一组对象与账本；跨包关联读取不等于跨权威域同步写依赖 | architecture |
| Package migration | 业务迁移 | 产品包升级声明的字段转换、状态映射与在途任务处置，经审阅作为接受结果落盘 | domain |
| Custom view | 专业视图 | 产品包交付的沙箱隔离工业交互视图，经统一界面运行时读取授权数据与提交动作 | frontend |
| Analytical projection | 分析投影 | 由接受结果单向派生的强类型 SQL 或列式只读存储，保留血缘、精确数值与标记裁剪 | architecture |
| Self-hosting | 自托管 | 企业在自己的环境部署和运营息壤，承担运维与恢复责任 | architecture |
| Bootstrapping | 自举 | 平台自身的应用也使用对外开放的构建、交付和升级能力，不享受隐藏特权 | intent |
| System product | 系统产品包 | 随宿主预装、交付内置应用的产品 | plan |
| Lane | 车道 | 当前按租户串行完成提交的临界区；等待可取消，不是业务权威域，亦不承诺先到先办 | architecture |
| Read image | 读取映像 | 某个已应用位置上读取所需租户状态的不可变快照 | architecture |
| Type description | 类型描述 | 宿主给出的一个类型的形状：字段、字段类型、选项、显示字段、标准动作、状态 | frontend |
| View definition | 视图定义 | 一个类型的列表怎样呈现：列、筛选、排序、分组与布局 | frontend |
| View | 视图 | 命名并保存的一组列表设置 | ux |
| Contract | 契约 | 界面运行时的底层：宿主给出的形状与唯一的写入 | frontend |
| Presentation | 表现 | 由官方模板改造一次、只认契约的界面组件 | frontend |
| Entry | 入口 | 应用菜单里的一项；代码里是一句声明 | frontend |
| Page archetype | 页面原型 | 列表、记录、画布、仪表盘四种之一 | ux |
| List | 列表 | 一类记录的集合页 | ux |
| Record | 记录 | 一个资源或一个对象；也指它的页面 | ux |
| Board | 看板 | 列表的一种布局：按选项或状态字段分列 | ux |
| Lines | 明细行 | 记录里的表中表；行有自己的字段 | domain |
| Reference | 引用 | 指向另一类对象的字段 | domain |
| Attachment | 附件 | 挂在记录上的文件 | domain |
| Activity | 活动 | 记录页上的时间线：评论、字段变更与状态流转 | ux |
| Channel | 频道 | 围绕主题、部门或项目的多人对话空间 | domain |
| Direct message | 私信 | 成员之间或个人随手记的直连会话 | ux |
| Thread | 话题 | 挂在主时间线某条消息下、在右侧面板展开的讨论串 | ux |
| Object card | 对象卡 | 消息中内联展示、按读者实时权限裁剪并可直接执行动作的业务记录卡 | ux |
| State | 状态 | 类型声明的流程位置；转换只由动作执行 | domain |
| Draft | 草稿 | 已保存、尚未发布的定义 | domain |
| Publish | 发布 | 把已保存的定义冻结并激活，业务用户此后才用到 | domain |
| Product pack | 产品包 | 产品在仓库里的作者态源与生成的制品；口语里也指产品 | domain |
| Xirang | 息壤 | 免费使用、开放扩展的企业业务应用平台正式产品品牌（协议与代码内兼容标识保留 `platform`） | intent |
| Xinger | 形而科技 | 筹备中的企业品牌；当前息壤由许强个人主导研发并在其法定权利范围内持有著作权，公司成立后拟作为运营主体与零号客户租户 | intent |
| Corporate entity | 法人主体 | 本企业或集团成员公司的工商注册身份、税号、经营范围、开票账户与资质产权主数据 | domain |
| Brand identity | 品牌识别 | 法人主体旗下的公司或产品品牌视觉规范、标准文案与传播资产，与法人注册身份解耦 | domain |
| Flagship pack | 旗舰包 | 第一个只用平台工具搭成、交给第一个客户的行业产品包 | plan |
| Public surface | 公开表面 | 未登录访客与搜索引擎可读的只读门户与受控留资入口，与工作区四类页面隔离 | ux |
| Section | 区块 | 公开页面下的有序明细行，按固定 `sectionkind` 映射 Astryx 标准表现，不含样式代码 | frontend |
| Live sandbox | 实时沙盒 | 公开区块内挂载的只读 `ObjectPreview`，用已发布类型描述与种子行在内存演示交互，不写宿主 | frontend |
| Visibility | 可见性 | 文档对象的受众分级（`internal` 工作区内部、`public` 公开门户与公开检索可读） | domain |

## 角色名

| English | 中文 |
|---|---|
| Owner | 所有者 |
| Editor | 编辑者 |
| Viewer | 查看者 |
| Discoverer | 发现者 |
| Builder | 构建者 |
| Integrator | 集成者 |
| Publisher | 发布者 |
| Administrator | 管理员 |
| Auditor | 审计员 |
| Business user | 业务用户 |
| Host operator | 宿主运维者 |

## 标记名

| English | 中文 |
|---|---|
| Internal | 内部 |
| Confidential | 机密 |
| Restricted | 受限 |
