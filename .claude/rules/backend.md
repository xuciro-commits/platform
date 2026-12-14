---
paths:
  - "capabilities/**"
  - "contract/**"
---

# 宿主与协议

- 动手前读 docs/backend.md；写入、读取、发布与三层开放架构见 docs/architecture.md。
- 只做 docs/plan.md 当前阶段的行，按 docs/roadmap.md 细目做；不预建分布式系统，不造无用抽象。
- 新代码放进拥有它的服务；`host` 与 `platform` 受 `shape-baseline.json` 棘轮约束，`make check` 强制拦截。
- 写入只经接受路径（含产品包业务迁移事实）；跨交易权威域协作只经版本化能力契约与补偿，禁止隐式同步写耦合（允许跨包本体关联读取）。
- 五类数值语义严格分离（`integer`/`decimal`/`float`/`money`/`quantity`）：编译、Expr、`Comparable`、下推与 `sql_projection` 严禁把精确数值降级为 `float64`，仅 `float` 用二进制浮点。
- 复杂行业计算走 WASM、连接器或受管服务产出类型化提案，不为行业特例膨胀 `expr` DSL 语法。
- 读记录 HTTP 路由只用 `rt.recordRead`；授权与分析投影标记剥离只经唯一授权决定点（D5）。
- `store.FrozenEpoch = 1` 为历史可读下界；推进 `FormatEpoch` 须负责人授权并附 `migration_<n>_<n+1>.go` 及实测旧条目升级用例。
- 改宿主类型后跑 `make contract`；改内核语义定点跑 `make test RUN=K<编号>` 与无上下文差异三问审查。
