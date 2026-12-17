# 前端

这份文档回答：界面代码放在哪，一个新界面怎样做出来，怎样确认它是对的。
界面该怎样用在 [ux](ux.md)，该是什么观感在 [design](design.md)，视觉令牌与组件规约在 [DESIGN.md](../DESIGN.md)。

## 规则

- 只有一个前端与一套统一界面运行时：`frontend/`（D8）。
- **默认生成与专业开放并存**：常规业务与组合页面由类型描述生成，先找 Astryx 官方模板与块改造一次供所有类型共用，只用 Astryx 组件与主题令牌（无裸元素、`className`、内联样式或硬编码色值尺寸）。
- **受隔离的专业视图（Custom View）**：针对 AGV 地图、工艺路线编辑器、APS 排程画布等工业复杂交互，开放受沙箱隔离的代码式专业视图契约——视图内部渲染自由，但**读取必须走宿主授权接口、写入必须经统一动作运行器、实时数据只走宿主订阅流、生命周期/语言/亮暗主题服从外壳统一调度**，无须修改 息壤源码。
- 读取与写入只经 `src/host/`；别处（含专业视图沙箱）不私发越权网络请求。写入只有一种：提交一个动作。
- 每个可见字符串在源码里是英文，经 `t()` 显示，同时在 `src/i18n/` 对应字典加简体中文。业务数据不翻译。
- 手写文件不超过 600 行；注释遵循根 `AGENTS.md`。
- 依赖是固定的一组：Astryx（组件、官方主题、命令行，三者同一版本，一起升级）、StyleX、Heroicons、React、Vite、TypeScript；
  验收用 Playwright。专用库负责人定了三个，到用它的那一行再加进 `package.json` 与检查的白名单：
  PDF 预览 `pdfjs-dist`（用时才加载）、图表 `recharts`（与官方模板一致）、节点画布 `@xyflow/react` 与 `elkjs`（`FlowCanvas` 用时才加载）、代码与公式编辑器一个（阶段 3，到时选定）。其余新增依赖先问负责人。

## 三层

界面分三层，下层不知道上层。

| 层 | 是什么 | 位置 |
|---|---|---|
| 契约 | 宿主给出的形状：类型描述、记录、动作目录，以及唯一的写入 `send` | `src/host/` |
| 表现 | 由一个官方模板改造一次得到的组件；只认契约，不认具体类型 | `src/pages/` |
| 入口 | 一句声明：哪个类型，用哪种表现 | `src/apps/<应用>/<入口>.ts` |

一个入口的全部代码：

```ts
import { recordList } from "../../pages/RecordList";

export default recordList({
  type: "build.connection",
  project: true,
  title: "Connections",
  about: "A connection is an external system this workspace reads from: a kind, an address and a credential reference.",
});
```

- 文件路径就是地址 `/<应用>/<入口>`，由 `src/apps/entries.ts` 自动收集，不在别处登记。
- 入口注册表只供应用装配与外壳读取；页面通过 recordRoutes 解析记录地址，通过 commandScope 注册命令，不反向装载入口。Vite 生产构建检查实际源码模块的静态及动态依赖图；循环依赖直接拒绝构建，类型依赖用 import type。
- 列、可分组的字段、新建与编辑的表单都取自类型描述。入口里不写界面代码。
- 归项目所有的类型写 `project: true`，新建时多一个必填的项目选择。
- 记录若指向另一处的一组记录（如对象类型指向它安装出的类型），写 `instances: { field, path }`，记录页多一个“打开记录”。
- 新建不是填一张表的平台入口（如发布版本），写 `creator`：一个收 `onClose`、`onDone(id)` 的对话框，取代通用的新建表单。业务类型不用它。
- 业务类型不需要入口：发布后它自动出现在“对象”里，得到同一套列表、看板、记录页与录入。
- 类型自己的视图定义（默认的列、保存的视图、默认布局）存在宿主，随类型一起发布与安装，不写在前端代码里。

## 目录

| 位置 | 职责 |
|---|---|
| `src/main.tsx` | 挂载：样式、主题、链接适配、外壳 |
| `src/router.tsx` | 地址即状态：读取路径、跳转、Astryx 链接的适配 |
| `src/recordRoutes.tsx` | 记录地址解析：装配注入内置入口映射，运行时按已安装应用选择地址；应用目录仅使用 Host 读取状态，拒绝后不得恢复旧目录 |
| `src/commandScope.ts` | 页面命令及最近记录的交互契约；外壳实现命令面板 |
| `src/peekScope.ts` | 打开与关闭记录预览的契约；RecordPeek 持有预览状态和界面 |
| `src/pages/fieldRules.ts` | 字段输入资格、提交时机与必填规则；不依赖输入控件 |
| `src/pages/referenceCreation.ts` | 引用内联创建契约；应用根注入同一个动作对话框，允许递归输入但不产生模块环 |
| `src/apps.ts` | 应用清单：每个应用的图标、分节菜单与入口 |
| `src/pages/icons.ts` | 可选图标：Heroicons 的一组，按短横线名字取；名为 `icon` 的文字字段用它挑，已安装应用与入口按类型的 `icon` 显示 |
| `src/apps/<应用>/<入口>.ts` | 入口声明 |
| `src/shell/` | 外壳：应用轨、应用侧栏、登录页、个人设置对话框 |
| `src/pages/` | 表现，以及建在表现上的入口形状 |
| `src/host/` | 会话、读取、写入、契约类型；唯一允许网络调用的目录 |
| `src/templates/` | 刚落地、还没改造完的官方模板；改造完就删，不长期保留 |
| `src/i18n.ts` | 语言、翻译、时区、货币与日期/数字格式的唯一公开入口；不依赖应用层代码 |
| `src/i18n/*.json` | 按职责拆分且键互斥的私有字典；只由 i18n.ts 读入 |

## 契约

| 要什么 | 从哪来 |
|---|---|
| 我是谁 | `GET /v1/me` |
| 类型描述：字段、字段类型、选项、显示字段、标准动作、状态 | `GET /v1/entities` |
| 动作目录：每个动作的参数 | `GET /v1/actions` |
| 租户中可见的应用、能力与专业视图 | `GET /v1/applications`、`GET /v1/capabilities`、`GET /v1/custom-views` |
| 专业视图沙箱制品 | `GET /v1/custom-views/<包>/<视图>/<sha256摘要>`（`sandbox allow-scripts` 与内联脚本哈希 CSP） |
| 记录集合 | `GET /v1/records/<类型>` |
| 单条记录 | `GET /v1/records/<类型>/<标识>` |
| 当前人的待办 | `GET /v1/inbox/items?tab=todo`，可按应用或入口对象限范围后翻页；不从已加载的记录推断 |
| 写入 | `send(动作, 标识, 载荷, 期望修订)`，经 host 内部唯一提交实现；重试沿用幂等键 |

- 读取用 `useRead(路径)`，结果是加载、就绪、拒绝、出错四态之一；表现四态都要画。
- 读取快照必须属于当前会话及当前请求（路径、请求体或路径集合）；切换作用域立即回到加载态或使用该作用域的缓存。同一作用域仍可静默刷新；旧会话迟到结果不得回填，宿主拒绝时废弃对应旧缓存。 同步格式化只读当前有效 Host 快照；人员目录索引由快照对象弱引用派生，不另存独立的人员名称事实。
- 网络请求、变更流、单次与批量提交均绑定发起时的会话；旧会话的迟到响应不得退出新会话，也不得使用新会话继续重试或发送剩余批次。
- 受保护二进制读取绕过浏览器 HTTP 缓存；共享 Blob URL 由 Host 按会话、路径和活跃使用者管理，最后一个使用者释放时撤销地址，不跨会话复用。预置静态头像不受影响。
- 整个应用只开一条 `/v1/changes`（`host/changes.ts`）；改到的类型命中一条读取时它静默重读，后台标签页回到前台补读一次。
- 写入被接受后，更新相关记录与列表的读取；未受影响的区域保留内容与焦点。被拒绝时，在发起处显示宿主可披露的原因。
- `make contract` 从宿主类型生成 `Api`。`make check` 在临时目录生成契约，和工作区的文件比较。
- 表现需要宿主没给的东西，就给宿主加字段或接口；不在前端猜，不在入口里补。

## 运行时的核心

界面运行时是平台重生的地方：宿主给出类型，运行时给出应用。三样东西撑着它，每样只有一个实现，所有表现只经它们。

| 核心 | 是什么 | 位置 |
|---|---|---|
| 界面描述 | `describe(类型描述, 动作目录)`：表现要的全部布局决定 | `src/pages/describe.ts` |
| 动作运行器 | `useAct()`：一次改变的全部交互 | `src/pages/act.tsx` |
| 视图状态 | 一份带版本的结构：一个列表此刻的样子 | `src/pages/view.ts` |

界面描述：

- 给出显示字段；分节（按字段的 `group`，原序，未分组的归 Details）；旁栏字段（`aside`）；可编辑字段（编辑动作的可填参数）；
  受限字段按宿主给出的布局原位显示无权查看；引用字段用宿主返回的显示名，编辑用 Typeahead 搜索目标类型；只读字段；条件显示（`when`）；lines 字段的列（`fields`）；明细（父类型声明的 inverse 集合，按集合接口读取可见行、修订与合计；子对象的创建、编辑、归档走运行器）；生命周期；列表的默认列（显示字段、必填、可搜索、选项与多状态流程的状态，至多六列）。
  `oneOf` 组由组里第一个字段代表：表单里合成一个控件（先选类型再搜记录），列表里只占一列，不给筛选。
- 给每个动作一个角色：创建、编辑、转换（生命周期里的）、其他（以一条记录为目标，进“⋯”）。
- 表现不直接读 `fields` 做布局决定。类型描述多了一个属性，只改 describe。
- 值怎样显示只有一个函数：`src/pages/values.ts` 的 `present`，与 [design](design.md)“数据怎样显示”逐行对应。
- 字段的两态：每种字段类型只封装一次查看态（`present`）与编辑态（`ParameterInput`），由 `PropertyField` 合成，全站没有编辑按钮与保存按钮。
  平时是无框的查看态，悬停微亮，点击原位成控件；选定或失焦即提交，Esc 撤销，保存中有微态，拒绝原因留在原位，输入保留；只读与只经动作写的字段锁在查看态。
  六处只用它：记录页属性区（冷门字段折进“更多属性”）、列表单元格、看板卡片（只用查看态）、侧滑抽屉、日历与甘特的条和卡、筛选取值（编辑态）与分组头（查看态）。

动作运行器：

- 有可填参数时按参数生成对话框。已有就地输入就用原控件。无参数的普通动作直接提交。
- 成员与动作的多值参数用可搜索的多选，动作选项仅来自所填应用。声明子字段的行参数用可增删的字段组。
- 删除、发布、安装、发送等不可撤销的高影响动作，提交前说明对象、范围与后果，确认按钮写出动词。发布确认读取宿主预检的记录与字段影响，拒绝时禁用确认。
- 只有宿主声明对应回程动作时才提供撤销。撤销仍经同一运行器，按当前授权与修订提交。
- 就地编辑的字段：成功不打断；被拒绝时原因显示在那个字段上，输入保留。应用内换页前等当前提交结束，拒绝时由用户选择留下或放弃。
- 其余被拒绝：原因回到发起的地方（记录页头的横幅、对话框、批量结果）。
- 等待宿主接受时保留原位置与输入；响应丢失时用同一提交标识重试。修订不符时取最新记录，对比原值、我的值与已保存值，按选择提交。
- 交互编排由 useAct 负责；表单、就地编辑与批量提交经 host 的 send/sendBatch，底层 submit 不对外公开。
- 一次意图一个幂等键：响应在路上丢了，用同一个键重试，宿主只接受一次。

视图状态：

- 结构 `{ version: 1, layout, columns, sort, filters, search, group, lanes, dates, month, density, stickyStart, stickyEnd }`，缺的键按默认读入；`filters` 保存控件的选择，取数前转成宿主 `domain` 的前缀条件。
- 可分享的视图状态用地址的 `view` 查询值编码，筛选、排序、分组、布局与列顺序即时写回；含敏感值的条件只经有权限的保存视图读取。列表按一页 100 条向宿主取数，带 `domain`、`sort`、`search`、`offset`、`limit` 与 `actions=1`，筛选时另读无筛选总数；宿主只给游标时，未读完用加号表示还有数据。
- Astryx Table 的行窗口只接纳纯文本单元且不接分组；记录表要放链接、状态点与布尔图标，因此每个列表（含分组）都由 `ListWindow` 开窗：
  表格自己的滚动区就是唯一滚动区，表头吸顶，按最常见的实测行高只渲染视口与前后各十二行。滚到末尾加载下一页；滚动位置按规范化视图存在会话中，返回时先恢复。
- 列声明了 `edit`（记录表取类型的编辑动作，入口用 `change` 指向一个动作参数）时，点一下选中行并打开详情，再点单元格就地编辑，用同一个 `PropertyField`：
  选项与引用直接展开，日期选定、选项选定即提交，文字回车或失焦提交，Esc 放弃；拒绝的原因留在单元格上。首列与生命周期字段不在格内编辑。
- 进入列表时按地址、成员设定的默认、类型默认依次取视图。日常调整只改当前视图。显式保存才更新 `SavedView.state`，旧版本经同一个迁移函数读入。
- 本体定义入口共用资源目录（资源目录与授权定义投影按完整 AssetRef 关联）；默认业务资源，可切平台或全部。来源区分内置定义、产品包定义和工作区定义；关系页区分独立关系定义和从已发布对象引用字段派生的关系。构建记录的原列表、看板、新建与发布从“管理定义”进入；浏览对象只列已发布且可见的类型。
- 对象类型的 `view` 随发布与产品包安装进入 `GET /v1/entities[].view`；没有该值或旧定义省略时，沿用 describe 的默认列。
- 视图栏提供“全部”与我的、共享的视图；“另存为视图”与“编辑视图”经 `work.view.save`、`work.view.share`、`work.view.remove` 和 `work.viewpreference.set` 保存定义、用当前表格覆盖、共享、改名、删除、置顶与个人默认。侧栏按当前对象类型列出可见保存视图，并按当前成员的置顶顺序排列；打开视图仍由宿主逐字段、逐记录授权。
- 对象类型记录页的转换明细直接创建或选择 `build.actiontype`：新建时写动作名称、标题、起始状态和只改状态的事务并发布；绑定对象后，对象发布把版本编入记录页的转换按钮。
- 对象类型记录页的“预览”页签用当前草稿字段、选项与状态构造临时类型描述，经同一个 describe 画出列表和记录页，并填两条示例行；预览只读，不提交记录。
- trunk 的构建者门槛从零走完整条路：新建对象类型、添加三个字段、定义两个状态与转换、查看预览、发布、录入记录并执行转换。

## 包的界面落点

- Delivery 的“市场”列出可安装版本并打开同一份审阅：依赖、应用、连接、受影响记录与保留引用；有未满足条件的版本在审阅中说明原因并禁用安装。“安装”只列已安装版本，并从同一对话框查看生命周期、保留数据，执行待卸载与退役。安装状态由包目录持有，不伪装成普通记录修订。
- `/v1/applications` 的 `menu` 投影成应用轨与侧栏；有 `object` 的页面进通用记录页，退役后宿主移除菜单即从外壳消失。
- 产品版本分发应用根与贡献。应用根声明入口；别的包只经贡献位放入口：`PackageDescriptor.Contributions` 的 `surface` 指位置，宿主按安装、启用与授权汇总。
- 应用的 `surface` 决定呈现位置：`work`（默认）独立进应用轨；`master-data` 由 `apps.ts` 的同一导航投影汇入一个主数据中心，首页、应用轨、侧栏、搜索、中心列表共享投影。各包仍使用原路由、角色与对象；旧 `/admin/master-data` 地址转到 `/master-data/overview`。
- 能力的入口由动作的 `uses` 带出，动作目录按绑定隐藏；扩展在目标记录页的落点到第一个扩展包时再做，其余位置随真实业务场景定义。
- 通用表现在 `src/pages/` 由平台用 Astryx 实现；行业专有复杂画布由产品包按受控专业视图契约交付并在隔离沙箱挂载，共享同一宿主授权读取、动作确认与错误披露（D8）。
- 有起始状态、无法由宿主静态确定目标状态的记录动作在“⋯”里，操作标题与参数标签由动作契约提供。
- 记录页的主动作和菜单都使用该记录的授权结果。管理安装使用卸载审阅的阻断原因；包退役后，旧应用的记录和历史链接按宿主读取权限回到同一对象记录的规范地址。
- 宿主从租户已安装版本、启用状态和当前成员授权生成可见内容。每项贡献按安装来源与稳定声明标识定位；升级保持这些标识和资源链接。
- 扩展声明引用受支持的目标类型、界面描述与动作。发布与安装审阅核对目标、依赖和版本。前端用原有页面、Astryx 与动作运行器呈现，租户提交声明制品。
- 安装计划展示依赖、版本与所需配置；授权管理员可查看待配置的能力与停用影响。动作参数、权限与执行结果以宿主为准，切换身份或租户时按新上下文重新读取。
- 对外由 `/mcp` 按连接绑定的租户、成员和授权范围投影读取与动作提案；确认使用同一宿主动作契约。
- 首个客户端先交付结构化结果与资源链接；需要原位交互时，再用 [MCP Apps](https://apps.extensions.modelcontextprotocol.io/) 验证外部宿主中的界面。

扩展位参考 [DeepSeek Harness](https://deepseek-harness.github.io/deepseek-harness/en/reference/subsystems/slots) 与 [Shopify Admin UI](https://shopify.dev/docs/api/admin-extensions/2026-01)。
目录与分发参考 [Magpie](https://usemagpie.ai/docs/plugins)、[OpenAI 插件](https://developers.openai.com/plugins/concepts/plugins) 与 [Claude 插件市场](https://code.claude.com/docs/en/plugin-marketplaces)。

## 表现

| 表现 | 给出什么 | 起点 |
|---|---|---|
| `frame` | 全站唯一的页边距与页头标题（返回、H1、主动作、说明行）；每个表现都用它，不另写页边距 | 官方 `LayoutHeader` 的页头 |
| `ListView`、`SmartView` | 内置视图不调模型。模型只编排组件与字段；`viewPlan.ts` 校验，纯图表补记录入口。预览保护真实记录，主动试用或保存后用原生编辑、动作与确认。未来与网站、仪表盘共用编排层，数据源和发布权限分开，不进事实内核 | 官方 `table-grouped`、`table-filter` |
| `TreeList` | 树表：父行由子行汇总（不存）；兄弟间排序，搜索剪枝后重算汇总并强制展开；只有一个根时默认展开它；方向键走树 | 官方 `table-tree` |
| `PlanView` | 平面图读取区域边界时，仅为无读取限制的必填数值输入字段还原序列化时省略的零。缺少边界定义时保留示意图。观测连接检查尚未完成时，实时流沿用断线重连的退避间隔。 | `Token`、`Dialog` |
| `BoardView` | 看板：按可编辑的选项字段分列，没有记录也列出每一列；拖卡即提交编辑动作；列头加号在那一列新建 | 官方 `kanban-board` |
| `CalendarView` | 日历：按日期字段排进月格（周一起），只取可见六周的记录，拖到另一天即提交编辑动作；拖动与看板共用 `drag.ts` | 官方 `Calendar` 的 `useCalendarDays`、`useCalendarNavigation` |
| `RecordPeek` | 记录侧滑抽屉：点引用字段与列表详情共用，显示页头、状态、字段、主动作与“打开完整页面”，Esc 关闭并回焦 | 官方 `Drawer`、`DrawerHeader` |
| `RecordPage` | 记录页：页头、页签（字段、活动、关联、文件）、右栏。活动是一条按类型可过滤的事件流：历史、评论与挂在这条记录上的记录（`oneOf` 引用它的类型），后者可就地新建、执行状态动作与置顶；关联与附件分别读宿主小节，页签进地址 | 官方 `work-item-detail`、`detail-page` |
| `SettingsTables` | 设置页：应用菜单里 `layout: settings` 的分组合成一页，每个对象一张可折叠的就地编辑表；按 `position` 排序的对象改用可拖动的列表（把手可键盘上下移） | 官方 `table-collapsible`、`createReorderable` |
| `Transitions` | 记录页头的状态流转：按类型的生命周期给出当前可做的转换，没有时把声明的状态不变动作提为主动作；有参数开表单，无参数且回不去的先确认 | 官方 `AlertDialog` |
| `RecordFields` | 记录页的属性区：按分节排 `PropertyField`，一次提交一个字段，没填的可选字段收起 | 官方表单组件的组合 |
| `ActionDialog` | 按动作参数生成的表单对话框 | 官方对话框与表单组件的组合 |
| `ParameterInput` | 按字段类型选输入控件；对话框与就地编辑共用 | 官方输入组件 |
| `MediaPreview` | 读一个文件的唯一入口：按内容类型（或扩展名）挑查看器，图片用灯箱，PDF 由 pdf.js 画在对话框里，Markdown 与纯文本按 Markdown 显示；加一种文件就是加一个查看器。文件页签与附件字段都用它 | 官方 `Lightbox`、`Dialog`、`Markdown` |
| `PropertyField` | 一个字段的查看态与编辑态：悬停微亮、点击原位编辑、选定或失焦提交；记录页、单元格、卡片、抽屉、筛选共用 | `present`、`ParameterInput` 与官方 `useClickableContainer` 的可按表面 |
| `DashboardPage` | 仪表盘：统计块与紧凑表格 | 官方 `dashboard` |
| `AppDashboard` | 应用首页：按应用声明的块出指标带与图表带（漏斗、柱图、占比条、折线），每块与每段点进带筛选的列表 | 官方 `dashboard` 与 `dashboard-cohort-funnel`，图用 recharts |
| `SettingsPage` | 设置页：左列各应用，右边按设置的类型出控件，失焦、回车或切换即提交；窄屏先列表后详情 | 官方 `settings-sidebar`，行取自 `SettingsRows`（个人设置对话框共用） |
| `PublicShell` | 公开表面外壳：居中顶栏、⌘K 公开检索、语言与亮暗切换、登录态感知主按钮与可选内联 `/webchat` 副驾抽屉 | 官方 `shell-top-nav` |
| `PublicPortalPage` | 公开营销与专题页：消费 `PublicPageProjection`，按序渲染区块并承接首屏快照水合 | 官方 `centered-hero` 与 `PublicShell` |
| `PublicSections` | 由区块类型选择首屏、特性、产品包目录、代码、演示、问答、咨询与 Markdown。工作区预览与公开页共用组件 | `centered-hero`、`documentation-technical` |
| `PageBlocks`、`ArticleBlocks`、`ContentComposer` | 反向区块集或知识长文本提供记录页签。对话创作按产品目录与当前草稿调用模型网关，校验声明后复用区块与 Markdown 预览，确认才走记录动作 | `RecordPage`、`ChatComposer`、`Markdown` |
| `PublicLiveSandbox` | 阶段、示例行与代码来自区块，预览中的状态变更只在本页生效 | `Grid`、`SegmentedControl` |
| `PublicDocsPage` | 桌面为左树、中间文章与右侧大纲，窄屏折叠目录。Markdown 与大纲共用标题锚点插件 | `documentation-technical`、`Outline` |
| `PublicMedia` | 按语言与亮暗选择图解、截图和静态封面 | `Card` 与主题令牌 |

用 `node scripts/portal-catalog.mjs ../platform-packages/catalog-appearance.json` 从包目录和同版本锁文件生成市场、独立页与封面。结果随门户夹具初始化，不覆盖既有租户记录。
公开主题修改后在 `frontend/` 运行 `pnpm exec astryx theme build src/pages/publicTheme.ts`。

入口形状建在表现上：`recordList`（一类记录）、`resourceList`（一类资源的目录）、
`objectBrowser`（所有已发布的业务类型）、`listPage`（任意读取路径）、`treeList`（层级）、`canvasPage`（任意读取路径画成节点图）、`dashboardPage`、`settingsPage`（按应用分组的设置）。
`listPage` 可按答案出列、接着读下一页、把搜索交给宿主，并把动作放进页头“新建”与详情栏；
新建要填的必填参数里有表单填不了的（json），就不出“新建”。

公开表面经 `src/host/portal.ts` 消费首屏 `#platform-public-snapshot`、请求 `/v1/public/portal/*` 并携带幂等键提交留资；
`Shell.tsx` 分发 `/welcome`、`/site`、`/site/{slug}`、`/docs`、`/docs/{space}` 与 `/docs/{space}/{slug}` 公开路由。

## 做一个新界面

1. 定位：它属于哪个应用，是四种页面里的哪一种（[ux](ux.md)）。哪一种都不是，先改 ux，不先写界面。
2. 判断动哪一层。多数需求是“所有类型都该有”，那就改表现或契约；只有“多一个菜单项”才是加入口。
3. 找官方的：`astryx build "<想法>"` 给出该用的模板与缺的块，`astryx search "<要什么>"` 找组件。
4. 落地模板到 `src/templates/<id>/`，只做三件事：把示例数据换成契约；补上模板缺的表现；改造完删掉落地的原件。
   模板的框架、间距与交互不动。找不到合适的模板，才组合官方的块。
5. 用任何组件之前先读它的属性：`astryx component <Name>`。不凭记忆写属性。
6. 空、加载、拒绝、出错四态都画；文字过 `t()` 并加中文；对照 [design](design.md) 的“不许出现”。
7. 核对（见下），然后报告改了哪些界面、负责人该看哪个地址。

Astryx 的命令都在 `frontend/` 里跑：

```bash
pnpm --dir frontend astryx build "<想法>"
pnpm --dir frontend astryx search "<要什么>"
pnpm --dir frontend astryx template <id> src/templates/<id>
pnpm --dir frontend astryx component <Name>
pnpm --dir frontend astryx docs tokens
```

`frontend/AGENTS.md` 下半部分是 Astryx 生成的用法说明，只用 `pnpm astryx init --agent-docs-path AGENTS.md` 在 `frontend/` 里刷新。
不带参数的 `astryx init` 会改写仓库根的 `AGENTS.md`，不要跑。

## 核对

验收时机以[三档验收](README.md#三档验收)为准；以下列出可用手段，不要求每次改动全部执行。

| 层 | 怎么做 |
|---|---|
| 静态（CI；本地按需） | `make check-frontend`：裸元素、内联样式、硬编码值、未批准的依赖与导入、没翻译的文字、注释、文件长度、类型检查与构建 |
| 真实数据 | `make frontend-host` 起 PostgreSQL 夹具宿主（仅星河科技，自带示例销售项目与 CRM）；`frontend/.env` 写 `PLATFORM_HOST=http://127.0.0.1:18511`；`pnpm --dir frontend dev`，打开 `http://localhost:8496`，登录页选 `admin-1` |
| 正式登录 | `make local` 起整套（身份服务在内）；入口 `http://localhost:8495` 就是 `frontend/` 的 Vite（热更新，代理到 18495），用身份服务里的账号登录。另开 8496 时 `deploy/local/identity.py` 也把它登记为允许的来源与回跳地址 |
| 主干验收 | `make trunk`：`frontend/e2e/` 按模块分文件，共用的在 `support.ts`，平时用 `make trunk-changed`、明确 SPEC 或 LAYER；影响广时不自动全量。统一 PG 测试池、按场景建独立数据库与文件目录，按需复用基准；不再起内存宿主；只走主干，每做一行给对应文件加一步，控件按角色与名字找 |
| 观感 | 亮色与暗色、窄窗口、中文各看一眼；然后交给负责人按 [design](design.md) 的六步看 |

检查报错就按它说的改，不改检查脚本。没有在浏览器里看过的界面，报告里要说没看过。

## 易错点

- 模块加载时不调用 `t()`，切换语言不会更新：模块级的文字写英文原文，显示时再翻译。动态的键要在字典里列全取值。
- 语言与外观存在成员资料里（`platform.profile.update`），由 `/v1/me` 带回；不存本机。换语言或切租户时外壳整棵重挂，页面里的临时状态会丢。
- 入口文件名必须是 `src/apps.ts` 里已有的入口；辅助文件放进子目录。
- 同一行里夹在 `>` 与 `<` 之间的英文会被当成没翻译的文字，例如行内的 `Promise<unknown>`；给类型起个别名。
- 单条记录读到的小数是 `{kind, value}`，用 `src/pages/values.ts` 的 `plain()` 取值、`shown()` 显示。
- Astryx 的 `TextInput` 没有失焦事件，就地编辑靠外层容器的失焦收口；包在每个输入外面会破坏表单布局，只包一层。
- 会话存在标签页里：新开的标签页要重新登录。
