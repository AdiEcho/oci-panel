# OCI Panel · 前端

React 19 + TypeScript + Vite + Tailwind CSS 4 + [glisse](https://www.npmjs.com/package/glisse)（Liquid Glass 组件库）构建的本机 OCI 控制台界面。

## 命令

- `npm run dev` — 开发服务器（`/api` 与 `/ws` 代理到 `localhost:8999`）
- `npm run build` — 类型检查并输出到 `dist/`，由 Go 后端静态托管
- `npm run typecheck` — 仅类型检查

界面文案为中文，设计取向为近黑控制台 + 单一朱红信号色，玻璃只用于导航、工具栏、弹窗与状态面板。
