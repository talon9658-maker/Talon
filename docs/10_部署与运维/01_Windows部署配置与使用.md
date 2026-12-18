# Windows 本地部署、配置和使用说明

> 本文供持有旧版 Windows 原生安装包的用户查阅。源码日常部署请使用 [Windows Docker Compose 部署](04_Windows_Docker_Compose部署.md)。

建议将包解压至可写且有余量的独立目录，例如 `D:\TALON`，避开同步盘和 Obsidian。应用自带静态页面与嵌入式 SQLite，无需安装 Go、Node、Python、Docker 或数据库服务，也不要求管理员权限。默认 `data` 存 SQLite、行情分片和 `backups`。

## 启动、验证与恢复

1. 用 `Get-FileHash .\TALON-<版本>-windows-amd64.zip -Algorithm SHA256` 与附带的 `.sha256` 比较。SHA-256 用于完整性检查，不是发布者签名。
2. 解压并双击 `start-talon.cmd`，打开 [本机工作台](http://127.0.0.1:18760/)。出现行情来源错误时可继续查看已保存数据；首次安装且来源不可用时，市场页没有本地行情。服务终端按 `Ctrl+C` 正常退出。
3. 在解压目录可用 `.\start-talon.cmd -offline` 暂停外部采集与通知，或者用 `-listen 127.0.0.1:18761 -data-dir D:\TalonData` 调整地址与数据目录。不要同时启动指向同一数据目录的实例。当前生效配置是命令行和可选通知环境变量，不读取下方 YAML。
4. 在「系统」创建核心或完整备份。若要恢复历史 Parquet，请选完整备份。停旧实例后使用 `.\talon.exe -offline -restore-from .\data\backups\<备份目录名> -data-dir .\recovered-data` 恢复至一个全新目录，核对内容后再用 `-data-dir .\recovered-data` 启动。
5. 程序升级涉及新 schema 时，按下方流程创建旧库恢复点并升级到新目录。不要复制正在写入的 `.db` 文件作为备份。

## 升级与回退

停止旧程序，保留上一版 `talon.exe`。使用解压出的新版运行；旧目录及新目录的父目录必须存在，新目录本身不能存在，也不能位于旧目录中。

```powershell
.\talon.exe -upgrade-from 'D:\TALON\data' -data-dir 'D:\TALON\data-next'
.\talon.exe -offline -data-dir 'D:\TALON\data-next'
```

第一条命令不会启动采集。它检查旧目录未被其他实例占用，创建并校验完整恢复点，随后只对新目录迁移。命令打印的恢复点保留在旧目录下的 `backups`，不会被自动轮换。若没有足够空间存放恢复点和新目录，或旧归档校验失败，命令拒绝升级，不降级为核心备份。当前恢复点沿用本地备份 2 GiB 总预算。第二条命令可先离线检查自选、策略、信号和历史 K 线，确认后再不带 `-offline` 启动并重新核对通知绑定。

回退时先关闭新版，不要把旧二进制指向已升级目录。使用上一版程序把命令打印的恢复点还原到另一个全新目录，再用上一版离线核对。升级之后才产生的数据不在该恢复点内，保留新版目录以便另行迁移。

```powershell
& 'D:\TALON\previous\talon.exe' -offline -restore-from 'D:\TALON\data\backups\<升级前恢复点>' -data-dir 'D:\TALON\data-rollback'
& 'D:\TALON\previous\talon.exe' -offline -data-dir 'D:\TALON\data-rollback'
```

## 建议配置模板（非已实现字段）

```yaml
server:
  listen: "127.0.0.1:18760"
  lan_enabled: false
ui:
  timezone: "Asia/Shanghai"
  theme: "dark"
  up_color: "green"
market:
  venue: "binance"
  kinds: ["SPOT", "USDT_PERP"]
  quote: "USDT"
  pools: {l2: 80, l3: 20, l4: 5}
storage:
  root: "./data"
  budget_gib: 20
  sqlite_cache_total_mib: 48
  keep_1m_days: {all: 30, focus: 180}
runtime:
  mode: "standard"
  shards: 4
research:
  enabled: false
notifications:
  external_enabled: false
```

程序默认值 → 用户配置文件 → 显式启动参数；个人界面和策略保存在业务库，避免同一字段有两个写入主体。端口、目录、数值上限、层级大小及保留期启动前校验。无效配置保留原版本并提示字段，禁止意外回退到公网。密钥只用凭据引用，详情见 [[10_安全与隐私设计]]。

## 首次使用路径

1. 核验发布包来源、版本和校验和，确认目录可写且预算不侵占系统空间。运行主程序，记录实际本机地址；端口冲突由用户确认变更。
2. 检查系统状态是否仅本机、数据库已迁移、目录及行情就绪。首次预热可能显示「样本不足」。若访问受限，查 [[02_故障诊断与恢复演练]]。
3. 搜索 BTC，分别查看现货和永续，加入自选。开启少量 L3 观察，核查资金与盘口的实际起始时间。
4. 在新闻源页逐一确认许可和最后成功，日历校准时区。先用观察策略检查证据，再开启正式通知。飞书或 Webhook 必须主动绑定后发送一条获授权的测试摘要。
5. 关闭浏览器验证后台仍在运行。关闭主进程或休眠将停止实时采集；下次启动查看补采摘要。正常退出留出事务排空时间，不强行复制活动数据库。

## 运维节奏

日常查看未就绪来源、补采和积压；每周审查空间增长、失效任务和异常策略；升级前先备份并记录旧版本。模式有节能、标准、高性能、研究、保护。前端关闭不改变正式策略；节能不能无提示篡改输入周期。[[01_数据分层与生命周期]] 规定清理顺序。
