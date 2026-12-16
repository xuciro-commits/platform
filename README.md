# Xirang · 息壤

[![License: Xirang Free Use 1.0](https://img.shields.io/badge/License-Xirang%20Free%20Use%201.0-blue.svg)](LICENSE)

**版权 / Copyright © 2026 许强 (Xu Qiang).** [权属声明 / Copyright notice](COPYRIGHT)。 源码许可范围的机器可读声明见 [REUSE.toml](REUSE.toml)。

**让企业改变做事的方法，不必重做软件，也不用改写旧账。**

工厂今天按件收货，明天按净重结算。谁来确认新规则？在途订单怎么办？AI 建议签收时，仓库刚改了数量，系统该听谁的？

息壤（Xirang）把这些问题放在同一套业务规则下。企业定义对象、关系和动作，工作区据此提供录入、查询和办理入口。行业做法装进可升级的产品包，不写进所有企业共用的内核。

**人和 AI 可以提出不同方案，但不能各记一套账。** 生效前核对身份、权限与当前条件；生效后保留结果。将来换掉界面、算法或模型，仍能说明一笔业务当时为什么成立。

## 免费使用与许可 / Free use & license

息壤后续自有版本及官方自研产品包采用[息壤免费使用许可证 1.0](LICENSE)（LicenseRef-Xirang-Free-Use-1.0），不再以开源软件发布。个人与企业可免费自用、自托管、配置及集成，不限规模、用户数与业务量；独立应用与产品包可自行授权，实施商可独立收费提供服务。

未经书面授权，不得再分发、换皮销售、以自己的平台名义投标交付、捆绑分发或对外经营息壤托管平台。用户依法享有的数据与独立作品权利不受影响。官方云服务、实施和技术支持可另行收费。

历史 Apache-2.0 版本的既有授权不受影响；第三方材料、贡献及依赖继续遵循其原有许可证。原 Apache-2.0 文本保留于 [LICENSES/Apache-2.0.txt](LICENSES/Apache-2.0.txt)。

Future first-party Xirang versions and official first-party packages are covered by the Xirang Free Use License 1.0, a proprietary free-use license. Lawful internal use and self-hosting are free without scale limits. Independent extensions and paid implementation services are permitted. Redistribution, white-label resale, unauthorized platform delivery and third-party hosted platform services require written authorization. Prior Apache-2.0 grants and third-party licenses remain effective.

**开放土壤，允许万物生长。 / Open the soil. Let everything grow.**

## 先验证一件事

在仓库根目录，用 Go 运行一个不需要启动整个工作区的验收用例：

```bash
(cd capabilities/server && GOTOOLCHAIN=auto go test ./host -run '^TestInvariantK1TransactionAuthoringAndReplay$' -count=1 -v)
```

看[用例本身](capabilities/server/host/transaction_authoring_invariants_test.go)：定义工作项，发布“完成”动作，创建并办理一条记录，再从接受结果恢复。恢复后工作项仍应为 `done`。这验证一条业务路径，不是全平台性能测试。

## 跑起来

准备 Go（版本见 [go.mod](capabilities/server/go.mod)）、Node.js 22.18 以上、pnpm 12 和可用的 Docker 环境。下面使用独立的 PostgreSQL 演示环境，不改本地配置文件。

夹具只使用本机已有的 `platform-postgres:18-vector` 镜像。首次运行若缺少它，先在仓库根目录构建：

```bash
docker build -t platform-postgres:18-vector -f deploy/local/Dockerfile.postgres .
```

终端一，安装前端依赖并启动夹具宿主：

```bash
pnpm --dir frontend install
make frontend-host
```

宿主就绪后，在仓库根目录另开终端：

```bash
PLATFORM_HOST=http://127.0.0.1:18511 pnpm --dir frontend dev
```

打开 [localhost:8496](http://localhost:8496)，在演示登录页选择 `admin-1`，进入「星河科技」查看示例销售项目和 CRM。演示环境不存放正式数据。

要运行含对象存储和登录服务的整套环境，按[本地运行说明](deploy/local/README.md)执行 `make setup` 和 `make local`。本地账号和密钥不得写入仓库。

## 从问题出发

| 想知道 | 入口 |
|---|---|
| 企业能怎样改变做法，如何判断交付有价值？ | [产品](PRODUCT.md) · [意图](docs/intent.md) |
| 一项建议何时成为事实，谁能批准，出错怎么恢复？ | [架构](docs/architecture.md) · [领域模型](docs/domain.md) |
| 哪些已有证据，哪些还在规划？ | [阶段与门槛](docs/plan.md) · [当前验收](docs/roadmap.md) |
| 如何开发、测试和交付？ | [Agent 与开发者约定](AGENTS.md) · [文档地图与验收](docs/README.md) · `make help` |

## 仓库边界

- [服务端](capabilities/server/)负责接受决定、读取与恢复；[契约](contract/)描述跨层协议。
- [现场](capabilities/field/)与[语音](capabilities/voice/)连接实时世界；设备观测和媒体流不等于已入账的业务。
- [工作区](frontend/)提供统一入口，也允许专业视图。[部署](deploy/)和[开发工具](scripts/)与业务包分开演进。
- 行业产品与能力契约位于独立的 [platform-packages](https://github.com/xuciro-commits/platform-packages) 仓库。包能使用平台能力，不能另开一条修改业务事实的捷径。
