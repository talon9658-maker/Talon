# TALON

数字资产市场情报与监控平台。V0.1 已接入 SQLite 交易目录与自选、Binance 公开现货及 USDT 永续行情、实时推送与行情工作台。真实双市场联调受当前网络的 HTTP 451 响应限制。

## Windows 构建与启动

构建需要 Go 1.26+、Node.js 20.19+（20.x）或 22.12+，以及 npm。在项目根目录运行以下命令。

```powershell
.\scripts\build.ps1
.\bin\talon.exe
```

打开 [本机工作台](http://127.0.0.1:18760/)。终端中按 `Ctrl+C` 关闭服务。默认使用当前目录下的 `data` 作为应用数据目录，同一数据目录只能由一个实例使用。端口或数据目录可通过 `-listen 127.0.0.1:18761`、`-data-dir D:/TalonData` 调整。`-listen` 仅接受回环地址。

首次启动会创建 `data/talon.db` 并拉取交易目录。行情源受限时可查看本机已保存的目录和自选，来源状态显示访问错误。使用 `.\bin\talon.exe -offline` 可暂停外部请求。

点击交易对可以查看缓存 K 线，切换周期、补采区间或设置人工监控等级。首页显示量价、持仓量及资金费率异动。已有自选和监控池优先采样，真实接入范围与待验项见开发进度。

工作台顶部的「新闻」显示 Fed、SEC、联合国和 CISA 的事件与原文，也支持手动录入公告。「日历」显示美联储会议日期并支持手工事件、改期和站内提醒。将资产固定到 L3 或更高可申请聚合成交采集，符合覆盖要求的分钟数据会出现在交易对详情。旧闭合 K 线逐步写入 `data/market-bars`，备份历史数据时请保留该目录和 SQLite 清单对应的文件。

「雷达」显示 L3+ 资产的主动成交、持仓量、机会与风险，以及各项数据覆盖率。交易对详情显示盘口与合约联动，异动可展开冻结证据。「策略」支持模板、预览、版本、观察、启用及暂停。已启用规则的命中会产生站内提醒和七档追踪任务。

在「策略」里可以主动开启当前标签页的桌面通知和声音。外部通知由启动环境中的 `TALON_FEISHU_WEBHOOK`、`TALON_ALERT_WEBHOOK` 启用，填写已获授权的公网 HTTPS 接收地址，`-offline` 时暂停外部投递。复盘显示各策略版本、正式或观察模式、窗口覆盖、收益和相对 BTC 的表现。

「系统」可以查看 SQLite、归档、备份及 Go 运行时状态，并生成本地一致性备份。恢复需要一个尚不存在的数据目录：

```powershell
.\bin\talon.exe -restore-from .\data\backups\talon-<备份编号> -data-dir .\recovered-data
```

如果 Go SDK 位于自定义目录，执行 `.\scripts\build.ps1 -GoExe <go.exe 的完整路径>`。前端依赖锁定在 `web/package-lock.json`。开发前端时，可用 `npm.cmd --prefix web run dev` 启动 Vite，并保持默认端口的 Go 服务运行。Go 构建前需先生成 `web/dist`，发布时该目录会嵌入可执行文件。

## 目录

| 目录 | 用途 |
|---|---|
| `cmd/talon` | Go 应用入口与退出信号 |
| `internal/app` | 启动、HTTP、WebSocket 和健康检查 |
| `internal/storage` | SQLite 迁移、交易目录版本和自选 |
| `internal/exchange/binance`、`internal/ingest` | 市场数据规范化、刷新与重连 |
| `internal/market` | 市场类型、行情快照与数据质量 |
| `web` | React、TypeScript、Vite、Ant Design 和静态资源嵌入入口 |
| `scripts` | Windows 构建命令 |
| `docs` | 产品设计、技术契约和版本任务 |

[开发进度](docs/08_研发实施/00_开发进度.md) · [V0.1 任务清单](docs/08_研发实施/02_V0.1最小行情终端任务清单.md)
