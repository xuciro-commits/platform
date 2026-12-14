---
paths:
  - "frontend/**"
---

# 前端

- 只有一个前端：`frontend/`，承载统一的界面运行时（会话、授权读取、动作运行器、实时订阅与生命周期）。
- 动手前读 docs/frontend.md；默认界面用技能 `platform-design`（配合 `impeccable`），守 docs/ux.md 十三条不变式、docs/design.md 禁止项与 `DESIGN.md` / `PRODUCT.md`。
- 默认生成与专业开放并存：常规界面由类型经 `src/host/`（契约）→ `src/pages/`（Astryx 官方模板改造表现）→ `src/apps/`（入口声明）生成，不为单个业务类型手写常规页面。
- 工业专有复杂交互（如 AGV 地图、工艺编辑器、排程画布）走受沙箱隔离的专业视图扩展契约：渲染实现开放，但读取、动作提交、权限拒绝与订阅必须经 `src/host/` 统一运行时，禁止私自直连外部存储或绕过动作契约。
- 默认 Astryx 界面先跑 `pnpm --dir frontend astryx build/search/component`，只用 Astryx 组件与主题令牌，不写裸 HTML 元素或硬编码颜色尺寸。
- 精确数值（`decimal`/`money`/`quantity`/`integer`）按宿主精确字符串或结构展示与编辑，不在前端用二进制浮点重算业务金额或比例。
- 每个可见字符串经 `t()` 并在 `src/i18n/` 配简体中文，术语取自 docs/glossary.md。
- 改完定点核对并用真实数据在浏览器查看；未在浏览器看过的界面如实汇报。
