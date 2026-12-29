# AgentHub Website (`website/`)

AgentHub 的独立双语产品官网与文档站（[https://hub.tokendancelab.com/](https://hub.tokendancelab.com/)），使用 Astro 静态构建并发布至 Cloudflare Workers Static Assets。本目录与仓库根 Go 模块及 `app/` pnpm workspace 完全解耦，独立维护依赖与构建产物。

| 入口 | 地址 |
|---|---|
| 产品官网 | https://hub.tokendancelab.com/ |
| 托管应用 | 已下线；详见 [本地安装指南](https://hub.tokendancelab.com/zh/docs/installation) |
| 源码仓库 | [TokenDanceLab/AgentHub](https://github.com/TokenDanceLab/AgentHub) |

## 边界说明

- 官网为纯静态站，不发起 OIDC、不处理授权回调、不持有客户端密钥或用户会话。
- `/login`、`/register` 及对应中文路由仅提示托管应用已下线并引导本地安装，均标记 `noindex`。
- `public/agenthub-desktop/` 为独立交互示意稿，使用示例数据并标记 `noindex`，不是在线应用。

## 开发与验证

在 `website/` 目录下执行：

```bash
pnpm install --frozen-lockfile
pnpm dev
pnpm check
pnpm test
PUBLIC_SITE_ORIGIN=https://hub.tokendancelab.com pnpm build
git diff --check
```

开发服务器仅监听 `127.0.0.1:4325`，构建输出为忽略目录 `out/`。普通 `pnpm build` 默认使用非生产占位域 `https://preview.hub.tokendancelab.invalid`（输出 `noindex` 与禁止爬取的 `robots.txt`）；生产构建须显式设置 `PUBLIC_SITE_ORIGIN=https://hub.tokendancelab.com`。
