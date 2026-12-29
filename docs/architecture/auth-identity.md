# 身份与认证

> 主架构：[architecture.md](../architecture.md) · 规则：[../../AGENTS.md](../../AGENTS.md)

## 概述

AgentHub 以 **TokenDance Account** 为唯一 OIDC 身份提供者，Hub Server 是 confidential OIDC relying party。身份由 Account 的 `(issuer, subject)` 绑定到 Hub-local user；产品授权由 Hub 本地 membership/resource/action 决定，OIDC 身份本身不授予 Hub 权限。

- Hub 只消费 Account 公开 OIDC discovery、authorization、token、UserInfo、JWKS endpoint。
- 不持有/调用 Account 管理 API、内部服务地址或数据库；endpoint 必须与配置 issuer 同源。
- TokenDance ID 已退役：历史 `users.tokendance_sub` 仅作 `retired` binding 审计数据，拒绝登录与自动认领。

## OIDC Flow

```text
Desktop（MyGo loopback）/ CLI
  → 生成 PKCE verifier + challenge
  → POST /client/auth/oidc/authorize          （Hub 创建 state + nonce）
  → 浏览器完成 Account 登录与授权
  → Account 回跳客户端 callback（code + state + iss）
  → POST /client/auth/oidc/callback
  → Hub 校验 PKCE/state/nonce/RFC 9207 iss
  → Hub 服务端交换授权码 → JWKS 校验 RS256 ID token → UserInfo sub 一致
  → 映射 (issuer, subject) → 签发 Hub access/refresh session

Web
  → POST /client/auth/browser/authorize       （Hub 持有 verifier，HttpOnly flow cookie）
  → 浏览器完成 Account 授权 → 回跳页面提交 code/state/iss
  → POST /client/auth/browser/callback
  → Hub 签发同源 HttpOnly browser session + CSRF token
```

原 native authorize/callback 在 browser session 启用后拒绝 `device_type=web`；旧 GET login callback 不属于当前契约。

## 身份映射

- `user_identities` 以 `(issuer, subject)` 为唯一身份键；首次登录创建或复用 Hub-local user，邮箱/昵称/头像不用于自动认领。
- 首登的 user、identity、device 与 refresh token 在同一事务提交。
- 每条 refresh token 绑定精确 `user_identities.id`；轮换在事务内完成 claim、撤销、替换，另一 active identity 不能复活已 retired binding。
- 状态 `retired` 的 binding 拒绝再次登录；恢复须走独立受审迁移流程。

## Token 边界（安全不变量）

- Account access token、ID token、client secret **只由 Hub 服务端**在 OIDC code exchange 中使用。
- **Account token 不能作为 Hub REST/WS bearer**。
- Hub REST 与 WebSocket 只接受 Hub 签发 HS256 native session，或配置后的同源 HttpOnly browser session。
- Hub access token 的 `sub` 是 Hub user ID，不是 Account subject；`user_id`/`device_id`/`device_type` 由 Hub session 写入。
- 浏览器、Desktop renderer、agent context 不接收 Account token、client secret 或 provider credential。
- 模型 provider key 只由 Edge adapter 通过 scoped secret 使用。

## Web 浏览器会话

- 响应只返回 `user`、`expires_at`、`csrf_token`；cookie 为随机 opaque token，PostgreSQL `browser_sessions` 只存 SHA-256 digest。
- Cookie：`__Host-agenthub_session`，`Secure; HttpOnly; SameSite=Lax; Path=/`，无 Domain；默认绝对 TTL 12h，上限 24h，不滑动续期。
- 刷新只通过 `GET /client/auth/browser/session` 恢复；不根据本地 metadata 猜测登录。
- cookie-auth unsafe 请求必须带精确 Origin 与 `X-Hub-CSRF`；WebSocket 不携带 bearer subprotocol，必须有精确 Origin；显式错误 bearer 不回退 cookie。
- 仅显式开发配置的 loopback HTTP 使用非 `__Host-` cookie 名；生产不能关闭 Secure。
- `POST /client/auth/browser/logout` 只撤销当前 browser session；`/logout/account` 先撤销本地会话，再返回 Account end-session URL（host-only cookie 全局退出），用短时 HttpOnly cookie + 一次性服务端 state 验证回跳。

## Desktop native 会话

- Desktop（MyGo）使用 Hub native token：`POST /client/auth/oidc/authorize` → 系统浏览器 → loopback callback `127.0.0.1:53682/callback` → `POST /client/auth/oidc/callback`。
- Hub 只签发自己的 HS256 access/refresh token；Desktop 将其存入 OS keyring 或进程会话，经 `getAccessToken()` 注入。
- 凭据存储走 `desktop-shell` 的 typed host API 与 OS keyring，renderer 不直接持有 raw 文件系统/进程权限。
- 新增 native JWT 内含 `identity_id / auth_generation / oidc_client_id`；REST、WS upgrade、inbound frame、outbound write 与 heartbeat 复验持久 generation、过期和当前 Account client。
- Hub refresh 只在明确 401/403 时清除本地 session；网络错误、429、5xx 保留 refresh token，避免把临时故障误判为登出。

## 已配对 Edge 设备凭据

- 用户会话只用于确认设备归属；独立 Edge 经 enrollment 获得设备专用 opaque credential，不借用 Desktop token，也不持有 Hub JWT 签名密钥。
- `/cloud/edge/register` 返回的 Edge API JWT（`aud=agenthub-edge / purpose=edge-api`）只用于访问 Edge API，不能用于领取任务或提交回调。
- 流程：Edge `POST /edge/enrollments/start` → 用户 Web 预览/确认 `POST /web/edge-enrollments/{preview,confirm}`（短码在 JSON body，不进 URL/log）→ Edge `POST /edge/enrollments/exchange` 一次性取回凭据（7 天到期）。
- Hub 只存短码、poll secret、设备 credential 的哈希；原值不进日志/审计 payload；响应 `Cache-Control: no-store`。
- 新 credential 只在 `/edge/device/*` 专用 middleware 解析；不能进入产品 session parser。每次操作复验 owner/device/task/run 归属、expiry、revoked、identity auth generation 与当前 OIDC client。
- `POST /web/edge-devices/{device_id}/revoke` 显式撤销；Account 全局退出或 OIDC client 变更使该 identity/client 下设备凭据失效。撤销通道不自动 kill 已在运行的模型请求。
- 配对使用 `cloud_edge` target + `pairedDevice` capability；runtime/workspace 以确认内容为授权上限，Edge 本地再次校验。

## 撤销与迁移

- `POST /client/auth/oidc/backchannel-logout` 校验 RS256 logout token（issuer/audience/iat/exp/sub/jti，拒绝 nonce/sid）；可在未知 subject 上保留 epoch。
- 事务内推进 `oidc_subject_epochs.generation`，撤销 browser sessions 与 refresh chains，记录 `(issuer, jti)` 与 claims digest；新登录与旧 callback 按 epoch 拒绝复活。
- 本实例撤销后重验该 identity 的全部 socket，发送 `auth.revoked {reason:"session_revoked"}` 并关闭；客户端收到后停止重连并清缓存。
- 迁移 0079 引入 browser sessions、subject epochs、logout JTI 与 refresh client 绑定。激活后不可回退到不检查 generation/client 的旧 API；正常恢复优先修复并前滚。
- 无效/撤销/过期会话返回 401；依赖故障返回 503 `auth_unavailable`，客户端不能把故障当作登出；CSRF/Origin 失败返回 403 `auth_csrf_invalid`。

## 生产配置

- 必填：`AGENTHUB_ACCOUNT_OIDC_ISSUER_URL`、`_CLIENT_ID`、`_CLIENT_SECRET`、`_REDIRECT_URI`；额外 callback 用 `_ALLOWED_REDIRECT_URIS`。部分配置或缺失在 production 启动失败；旧 provider 环境变量被拒绝。
- Web cookie lane 额外配置：`AGENTHUB_BROWSER_SESSION_ORIGIN`、`_REDIRECT_URI`、`_POST_LOGOUT_REDIRECT_URI`；`_SECURE` 默认 true，`_TTL` 默认 12h。未配置 origin 时不注册 browser-session 路由。
- 代理保留公共 Host，直接转发 `/client/auth/*`，不能把 back-channel 或 logout callback 重定向到 SPA fallback。
- 安全边界：ID token 固定 RS256 + JWKS；校验 issuer/audience/azp/nonce/exp/iat；redirect URI 精确匹配，非 loopback 必须 HTTPS；discovery endpoint 必须同 issuer origin；token/secret/cookie/code 不进日志/evidence/agent context。

## 证据边界

真实 Account 登录（L3）必须走真实 issuer、真实浏览器授权码交换与真实 UserInfo；fixture、stub、自签 Hub JWT 或只验证配置形状不能冒充 L3。证据等级记录以 `scripts/verify/verify-real-e2e-contract.py` 为准。
