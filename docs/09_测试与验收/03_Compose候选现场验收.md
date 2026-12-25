# Windows Compose 候选现场验收

本文件适用于待验收候选，不是正式发布证明。只在 Windows Docker Desktop 的 Linux containers 模式执行。不需要启动交易或开放局域网端口。

## 独立主机与数据保留

1. 核对交付 ZIP 的 SHA-256；解压后确认 `image.json`、`.env.example`、`talon-image.tar` 和 `compose.yaml` 同属该包。运行 `docker load -i .\talon-image.tar` 后，核对镜像标签与 `image.json`；用 `docker image inspect <镜像标签> --format '{{.Id}}'` 记录宿主看到的镜像标识。不要复制既有实例的 `.env`。
2. 在解压目录复制 `.env.example` 为 `.env`，选择空闲的工作台和数据库回环端口，按 `DOCKER.md` 初始化数据库凭据。首次验收设置 `TALON_OFFLINE=true`，留空外部通知字段。用独立项目名执行 `docker compose -p talon-acceptance up -d --no-build --wait`，记录浏览器是否打开、`/api/v1/health` 的版本及 `ready`、`docker compose -p talon-acceptance ps` 状态。验证 Docker 内的 PostgreSQL 已就绪，宿主无需安装 Go、Node 或 Python。
3. 新建一条明确标为测试的手工新闻，记下事件 ID。执行 `docker compose -p talon-acceptance up -d --no-build --force-recreate --wait`，核对同一事件仍在。使用 `docker compose -p talon-acceptance stop` 停止；不要用 `down -v`。升级与回退流程见包内 `DOCKER.md`。

## 真源与授权通知

- 第一轮离线检查通过后，才在允许访问公网源的环境查看真源。解除离线后，要求 Binance 现货与 USDT 永续均有实际被采纳的新鲜报价；`403`、`451`、无报价及本地回放均不通过此项。不绕过来源限制。新闻另存实际来源、原文链接、发表/采集时间；跨来源印证需对照两份独立原文，转载不是第二源。
- 外部通知只在拥有接收方明确授权的测试地址时验证。用独立测试规则产生一条新通知，记录站内信号 ID、尝试状态、接收端实收时间，确认静默或重启不会重发历史消息。原始地址、令牌不要写入报告。未授权时保持空值，标为未执行。
- 待双市场真源可用后，再对同一个候选容器做 72 小时观测。由 PowerShell 7 在解压目录执行：

```powershell
.\scripts\soak-compose.ps1 -Project talon-acceptance -OutputDirectory D:\TalonEvidence\compose-72h
```

检查 `run.json` 的容器身份连续、采样间隔、HTTP 失败及 `dualMarketCoverageComplete`；另核对 `samples.jsonl` 的新闻来源、资源和归档变化。采样脚本完成不等于覆盖通过。真实运行观测不做性能压测或语言跑分。

## 证据归档

记录候选标签、ZIP SHA-256、镜像标识、Windows/Docker Desktop/Compose 版本、数据来源与时段、操作、结果、证据文件和待处理问题。把「通过」「失败」「未执行」分列。单机离线演练不能替代独立主机、真实跨源样本、真实通知或长稳证据。
