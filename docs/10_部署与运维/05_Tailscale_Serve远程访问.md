# Tailscale Serve 远程访问

本方案不修改 TALON 现有代码，只在原有 Compose 服务前增加一个仅监听本机回环地址的反向代理，再由 Tailscale Serve 通过 tailnet 私网提供 HTTPS 访问。默认不启用 Funnel，服务不会暴露到公网。

## 原理

TALON 只接受 `Host=127.0.0.1:<端口>` 和 `Origin=http://127.0.0.1:<端口>` 的请求（见 `internal/app/http.go`）。Tailscale Serve 转发时会保留 tailnet 域名作为 Host，直接指向 TALON 会被拒绝为 `invalid_host` / `invalid_origin`。

因此链路为：

```text
手机/电脑(Tailscale) --HTTPS--> Tailscale Serve --HTTP--> 127.0.0.1:18761
  --Docker 网络--> Caddy(改写 Host/Origin) --> talon:18760
```

`compose.tailscale.yaml` 增加 `tunnel-proxy` 服务，加载 `deploy/tailscale/Caddyfile`；原有 `compose.yaml`、Go 代码和前端代码保持不变。

此外，从聊天窗口或其他网站点击链接打开工作台时，浏览器会给顶层页面导航带上 `Sec-Fetch-Site: cross-site`，TALON 会返回 `invalid_request_site`。Caddyfile 仅对顶层文档导航（`Sec-Fetch-Dest: document`）移除该请求头，页面加载后的 API 和 WebSocket 请求不受影响，跨站调用仍会被拒绝。

## 前置条件

1. 本机已安装并登录 Tailscale（与手机/其他电脑处于同一 tailnet）。
2. 在 Tailscale 管理后台的 Tailscale Settings → General 中启用 MagicDNS 和 HTTPS Certificates。
3. 原有 TALON 已至少部署过一次（`.\scripts\deploy.ps1`），本机已有 `talon-local:<版本>` 镜像。

## 启动

在项目根目录用 PowerShell 7 运行：

```powershell
.\scripts\tailscale-serve.ps1
```

脚本会：

1. 用 `compose.yaml` + `compose.tailscale.yaml` 启动 TALON 和 `tunnel-proxy`；
2. 执行 `tailscale serve --bg http://127.0.0.1:18761`；
3. 打印实际访问地址 `https://<本机名>.<tailnet>.ts.net/` 和服务状态。

若 PowerShell 提示权限不足，请以管理员身份运行。端口冲突时可用参数调整代理端口（同时避免与 `.env` 中的 `TALON_PORT` 相同）：

```powershell
.\scripts\tailscale-serve.ps1 -ProxyPort 18762
```

## 日常更新

与之前一致，先运行 `.\scripts\deploy.ps1` 更新 `talon` 服务。代理容器无需重新构建，更新后仍可继续通过同一个 tailnet 地址访问。

## 验证

1. 在已登录同一 tailnet 的设备上打开脚本输出的 HTTPS 地址，确认工作台正常加载、行情 WebSocket 实时刷新。
2. 点击一次写操作（例如切换自选或保存设置），确认没有出现 403 `invalid_host`、`invalid_origin` 或 401 `session_required`。
3. 在未登录该 tailnet 的设备或公网环境访问该地址，应无法连接。
4. 本机回环访问仍可用：<http://127.0.0.1:18760/>。

## 停止与排查

```powershell
# 查看当前 tailnet 转发规则
tailscale serve status

# 移除本机所有 Serve 规则（不会停止 TALON 容器）
tailscale serve reset

# 仅停止代理容器
docker compose -f compose.yaml -f compose.tailscale.yaml stop tunnel-proxy
```

- **403 invalid_host / invalid_origin**：确认访问的是 `tailscale serve status` 中显示的地址，并检查 `tunnel-proxy` 是否使用了仓库内的 `Caddyfile`。
- **无法打开页面**：确认访问设备已连接 tailnet，且管理后台已开启 HTTPS 证书。
- **Cookie 或写操作失败**：确认没有经过会删除 `Cookie`、`Origin` 的其他代理，且浏览器未禁用 Cookie。
- **代理容器无法解析 talon**：确认使用 `-f compose.yaml -f compose.tailscale.yaml` 同时启动，两个服务需在同一 Compose 网络中。

## 安全说明

- Tailscale Serve 仅对 tailnet 内设备可见；不要额外开启 `tailscale funnel`，否则会直接暴露到公网，而 TALON 当前没有登录认证。
- 代理仅发布到 `127.0.0.1:18761`，不要改成 `0.0.0.0`。
- 不要执行 `docker compose down -v`，否则会删除 SQLite 与 Parquet 数据卷。
- 数据备份仍通过工作台「系统」页生成，本方案不改变备份与恢复流程。
