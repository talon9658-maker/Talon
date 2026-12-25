# Windows Docker Desktop · Docker Compose 部署

在 Docker Desktop 中启用 **Linux containers**（通常使用 WSL 2 后端）。PowerShell 中执行 `docker info --format '{{.OSType}}'`，应返回 `linux`。运行发布包不需要 Windows 宿主安装 Go、Node.js、Python 或数据库服务；只有从源码构建时才需要下载构建依赖。

## 从交付包启动

核对 ZIP 的 SHA-256，解压并进入包含 `compose.yaml` 的目录，然后执行：

```powershell
docker load -i .\talon-image.tar
Copy-Item .env.example .env
docker compose up -d --no-build --wait
docker compose ps
```

打开 [TALON 工作台](http://127.0.0.1:18760/)，使用 `127.0.0.1`，不要改成 `localhost`：应用按端口配置验证 HTTP Host 和 Origin。容器内绑定 `0.0.0.0:18760` 供 Compose 转发，但 Windows 宿主只发布 `127.0.0.1`；不要改成 `0.0.0.0`，不要转发给局域网或互联网。该实例用于单用户本机，不包含登录认证。

## 日常部署

在源码仓库根目录用 PowerShell 7 执行。默认复用当前 Compose 项目、端口、工作目录和命名卷。

```powershell
.\scripts\deploy.ps1
```

脚本优先使用 Docker 构建，失败时调用本机 Go、Node.js、pnpm 和 Git for Windows 的 CA 证书交叉构建 Linux 镜像。可用 `-Build Docker` 或 `-Build Local` 固定方式。本机依赖已按锁文件安装时可加 `-SkipInstall`。镜像标签默认为 `git-<短提交号>`，重复部署当前标签会追加 `-rebuild`。使用 `-Version <新标签>` 可以指定版本。

部署脚本以 UTF-8 读取构建日志，退出时恢复终端原有编码。

Docker 构建无法直连官方依赖源时，在 `.env` 中设置 `TALON_GOPROXY`（如 `https://goproxy.cn,direct`）和 `TALON_NPM_REGISTRY`（如 `https://registry.npmmirror.com`）即可切换镜像源，无需修改 Dockerfile。若使用会替换 HTTPS 证书的加速器（如 Steam++），容器内会报 `x509: certificate signed by unknown authority`，需先关闭其系统代理或改用不会改写证书的代理。

新镜像先执行 `-check-upgrade`。库已兼容时直接更新服务。需要迁移时，脚本先停服，调用 `-upgrade-from` 建立完整恢复点，再在原卷内的全新目录升级。容器健康且宿主端口的 `/api/v1/health` 返回预期版本后，脚本写回 `.env` 的版本和升级后的目录。原服务正在运行时，迁移或切换失败会尝试恢复原镜像及目录。若中途手动中断，请先核对 `docker compose ps -a` 与 `.env`。

## 隔离开发环境

从源码开发默认使用 `dev` 标签。只在新工作区复制 `.env.example`，不要覆盖已有实例的 `.env`。以下示例使用单独的 Compose 项目、端口和数据卷，避免替换日常实例：

```powershell
Copy-Item .env.example .env.dev
```

在 `.env.dev` 中设置 `TALON_PORT=18761`、`TALON_OFFLINE=true`，然后执行：

```powershell
docker compose --env-file .env.dev --project-name talon-dev up -d --build --wait
```

如果 Docker Hub 无法拉取构建镜像，可直接使用交付包，或在已有 Go、Node.js 和依赖缓存的 Windows 环境中交叉构建。示例：

```powershell
.\scripts\build-docker-local.ps1 -SkipInstall -GoExe 'C:\path\to\go.exe'
docker compose --env-file .env.dev --project-name talon-dev up -d --no-build --wait
```

本地脚本用 Git for Windows 的公共 CA 或 `-CABundle` 指定的可信 PEM。不要传入私钥或个人证书。只有 `web/node_modules` 已安装时才用 `-SkipInstall`；Go 模块没有缓存时仍需能够访问已有 Go 模块源。

## 配置和排查

| `.env` 项 | 用途 |
|---|---|
| `TALON_PORT=18760` | 宿主端口；若端口占用，改为 18761 或其他空闲端口，用新的 `127.0.0.1` 地址访问 |
| `TALON_OFFLINE=false` | 改为 `true` 暂停外部市场和新闻请求以及外部通知；本地缓存仍可使用 |
| `TALON_GO_MEMORY_LIMIT=512MiB` | Go 运行时软目标，不是容器硬内存限额 |
| `TALON_DATA_DIR_NAME=workspace` | 命名卷中的工作目录，使用简单目录名；恢复或升级后可切换到新目录 |
| `TALON_VERSION` | 本地镜像标签。必须与 `docker load` 输出或源码构建选择的版本一致 |
| `TALON_FEISHU_WEBHOOK`、`TALON_ALERT_WEBHOOK` | 可选授权通知地址，默认空。仅在获得接收方授权后配置，勿提交 `.env`；有 Docker 管理权限的用户可以读取运行环境 |

```powershell
docker compose logs --tail=100 talon
Invoke-RestMethod http://127.0.0.1:18760/api/v1/health
docker compose stop
```

健康表示服务与存储就绪，不表示 Binance 或新闻源已连接。若行情空白，检查市场状态、Docker Desktop 网络、`TALON_OFFLINE`，不要用缓存或测试行情冒充实时报价。系统页在 Linux 容器报告当前 RSS 和 TALON 进程 CPU，不报告 Windows 私有提交；Docker 镜像与 Docker 日志不计入应用 20 GiB 数据目录预算。容器日志由 Docker 轮换。

包含迁移 036 的版本在系统页提供「行情源质量事件」；迁移 037 扩展到主动成交和盘口，区分市场连接、标的缺口和本地处理失败。重试不重复报，连接打开或移出监控都不算数据恢复。查看明细不会触发外部请求或补采。当前候选状态与切换流程见仓库 `docs/08_研发实施/10_Docker_Compose候选交付.md`。

## 在 Navicat 查看 SQLite 数据

TALON 的数据库是嵌入式 SQLite。Navicat 通过本地数据库文件连接，SQLite 没有可映射的数据库服务端口。在源码仓库中用 PowerShell 7 执行：

```powershell
.\scripts\export-navicat.ps1
```

脚本从正在运行的 Compose 服务读取活动数据卷，生成并校验一致性快照，输出 `data/navicat/talon.db` 的完整路径。在 Navicat 选择「新建连接 → SQLite」，选择现有数据库文件并打开该路径。要查看更新数据，先关闭该连接，再运行导出脚本并重新打开。导出使用 Dockerfile 中的 Node 构建镜像，镜像缺失时由 Docker 拉取。

快照包含导出时已写入 SQLite 的数据表。已归档的 Parquet 文件仍保存在 Docker 数据卷中，完整导出使用下一节的完整备份。

通过 Navicat 在线查询已提交数据的迁移设计见 [PostgreSQL 17 迁移方案](06_PostgreSQL迁移方案.md)。

## 数据目录、备份与升级

SQLite、Parquet 与本地备份保存在 Docker 命名卷中，默认容器路径 `/data/workspace`。普通 `docker compose down` 保留命名卷，重建容器后数据仍在。**不要使用 `docker compose down -v` 或清理该卷**，除非确认已有可恢复的异地备份且确实要删除数据。不要把 SQLite 活动目录直接放到 Windows/同步盘的 bind mount。保持 Compose 项目名不变，否则新项目会创建另一份卷。

在「系统管理」可创建核心备份。需要连同 Parquet 一起保存时，通过接口创建完整备份。默认端口下，在 PowerShell 运行以下命令，修改过端口时使用实际地址。

```powershell
$talonApi = 'http://127.0.0.1:18760/api/v1'
$talonAuth = Invoke-RestMethod "$talonApi/session" -Method Get -SessionVariable talonSession -Headers @{ 'X-Talon-Session' = '1' }
Invoke-RestMethod "$talonApi/system/backups?scope=full" -Method Post -WebSession $talonSession -Headers @{ 'X-Talon-CSRF' = $talonAuth.csrf_token }
```

使用接口返回的 `name` 替换示例中的备份目录名，再用 `docker compose cp` 导出到 Windows。若设置过 `TALON_DATA_DIR_NAME`，请使用实际工作目录。

```powershell
docker compose cp talon:/data/workspace/backups/<备份目录名> .\backup-export
```

容器恢复到新目录，先停止主实例：

```powershell
docker compose stop talon
docker compose run --rm --no-deps talon -offline -restore-from=/data/workspace/backups/<备份目录名> -data-dir=/data/recovered
```

编辑 `.env` 设置 `TALON_DATA_DIR_NAME=recovered`，先离线启动并核验自选、策略及历史。迁移旧 schema 时，载入新镜像并设置 `TALON_VERSION`，保持旧容器停止，再运行：

```powershell
docker compose run --rm --no-deps talon -upgrade-from=/data/workspace -data-dir=/data/next
```

记下升级前完整恢复点，切换 `TALON_DATA_DIR_NAME=next` 后再启动新版。若需回退，关闭新版，切回旧镜像，用旧版 `-restore-from` 将该恢复点还原至第三个新目录；不要让旧镜像直接打开新版数据库。备份有校验和但不是发布签名，重要数据应保留独立于 Docker 卷的副本。
