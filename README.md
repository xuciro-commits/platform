# Xirang · 息壤

[![License: Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](LICENSE)

息壤（Xirang）是一个全源码开放的企业业务应用平台：声明业务对象，就得到能用的应用；行业知识做成能安装、能升级的产品包。

- 内核的模型向 Palantir Foundry 看齐：业务对象，动作是唯一的写入，处处受治理，每次改变都可追溯。
- 应用框架的体验要胜出 Frappe：声明一个类型，就得到现代的列表、看板、记录页、录入、权限与接口，不写前端代码。
- 行业应用不进平台代码：制造、酒店、供热这些行业的概念，只在产品包里用对象与动作表达，经市场安装与升级。

## 开源与许可 / Open source & license

息壤的全部自有源码统一采用 [Apache License 2.0](LICENSE)（SPDX: `Apache-2.0`）。开放范围包括内核、后端宿主、前端、业务模型与运行时、SDK、协议、CLI、开发工具、部署脚本，以及[官方自研产品包](https://github.com/xuciro-commits/platform-packages)。

- 个人与企业均可免费使用、商用、自托管、修改、集成、再分发与销售衍生产品，无企业规模、用户数或业务量限制。
- 不区分功能受限的社区版与付费企业版，不以付费许可证解锁自有核心功能；不要求公开合法的闭源衍生作品。
- 使用与分发须遵守 Apache-2.0，包括适用的版权、许可、修改声明、NOTICE 及专利条款。第三方代码、素材和数据保留各自的许可及归属；Apache-2.0 不额外授予息壤品牌或商标使用权。
- 官方云服务、实施、技术支持、运维和其他增值服务可以独立收费，但不限制依法使用开源软件的权利。

All Xirang-owned source code is licensed under Apache-2.0, including the core, backend, frontend, runtime, SDKs, protocols, developer tools, deployment scripts and official first-party packages. Individuals and organizations may use it commercially, self-host, modify, redistribute and sell derivative products without size or usage limits, subject to the license. No source-disclosure requirement or paid feature unlock is imposed by Xirang. Third-party materials retain their own terms; trademarks are not licensed beyond the Apache-2.0 terms. Optional hosting and services may be paid.

**开放土壤，允许万物生长。 / Open the soil. Let everything grow.**

## 现在到哪一步

还没有客户在用。当前阶段是“类型即应用”。阶段、门槛、下一步与先不碰的东西，都在[长期规划](docs/plan.md)里；别处不写进度。

## 跑起来

需要 Go 1.27、Node.js 22.18 以上、pnpm 12。

```bash
pnpm --dir frontend install
```

```bash
make frontend-host
```

`make frontend-host` 起一个独立 PostgreSQL 夹具宿主（`http://127.0.0.1:18511`），只创建中文名为「星河科技」的演示租户，自带示例销售项目与 CRM。
在 `frontend/.env` 里写一行 `PLATFORM_HOST=http://127.0.0.1:18511`，然后另开一个终端：

```bash
pnpm --dir frontend dev
```

打开 [http://localhost:8496](http://localhost:8496)，在登录页选 `admin-1`。

带 PostgreSQL、对象存储与登录服务的整套环境用 `make setup` 和 `make local`，需要 Docker，说明见[本地运行](deploy/local/README.md)。
本地账号保存在 `.build/local/`，不要写进代码或提交。

## 开发与验收

日常定点测试，提交钩子做快速检查，GitHub 做轻量集成检查；发版前在本地运行一次 `make verify`。
完整规则、选择命令和发版证据要求见[三档验收](docs/README.md#三档验收)。

## 文档

十份，按问题分。规矩见[文档地图](docs/README.md)。

| 想知道 | 读 |
|---|---|
| 为谁、凭什么赢、什么不做、哪些决定不能动 | [意图](docs/intent.md) · [PRODUCT.md](PRODUCT.md) |
| 现在在哪、下一步、什么先不碰 | [长期规划](docs/plan.md) |
| 系统的组成，写入、读取、发布的路径 | [架构](docs/architecture.md) |
| 资源、类型、对象、动作、权限、产品包 | [领域模型](docs/domain.md) |
| Go 代码的位置与规矩 | [后端](docs/backend.md) |
| 界面代码的位置与做法 | [前端](docs/frontend.md) |
| 导航、页面、操作、文字 | [界面与交互](docs/ux.md) |
| 观感与禁忌、视觉令牌与规约 | [审美](docs/design.md) · [DESIGN.md](DESIGN.md) |
| 名字与翻译 | [术语表](docs/glossary.md) |

## 仓库

```text
capabilities/server   宿主：内核、服务、HTTP 入口（Go）
contract              内核协议（protobuf）
frontend              前端：由类型生成界面（React、Astryx）
platform-packages     独立仓库：业务包、版本制品与平台验收夹具
deploy                本地、容器与无 Docker 的部署
scripts               检查、生成、打包
docs                  十份文档
```

```bash
make help
```

代理与人共用的工作约定在 [AGENTS.md](AGENTS.md)。
