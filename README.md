# TALON

数字资产市场情报与监控平台。当前为 V0.1 的 T01-01 工程骨架，包含本机 Go 服务、健康接口和 React 工作台。行情区显示数据接入状态。

## Windows 构建与启动

构建需要 Go 1.26+、Node.js 20.19+（20.x）或 22.12+，以及 npm。在项目根目录运行以下命令。

```powershell
.\scripts\build.ps1
.\bin\talon.exe
```

打开 [本机工作台](http://127.0.0.1:18760/)。终端中按 `Ctrl+C` 关闭服务。默认使用当前目录下的 `data` 作为应用数据目录，同一数据目录只能由一个实例使用。端口或数据目录可通过 `-listen 127.0.0.1:18761`、`-data-dir D:/TalonData` 调整。`-listen` 仅接受回环地址。

如果 Go SDK 位于自定义目录，执行 `.\scripts\build.ps1 -GoExe <go.exe 的完整路径>`。前端依赖锁定在 `web/package-lock.json`。开发前端时，可用 `npm.cmd --prefix web run dev` 启动 Vite，并保持默认端口的 Go 服务运行。Go 构建前需先生成 `web/dist`，发布时该目录会嵌入可执行文件。

## 目录

| 目录 | 用途 |
|---|---|
| `cmd/talon` | Go 应用入口与退出信号 |
| `internal/app` | 启动配置、数据目录锁、本机 HTTP 和健康检查 |
| `web` | React、TypeScript、Vite、Ant Design 和静态资源嵌入入口 |
| `scripts` | Windows 构建命令 |
| `docs` | 产品设计、技术契约和版本任务 |

下一项为 SQLite 目录及自选持久化（T01-02）。[V0.1 任务清单](docs/08_研发实施/02_V0.1最小行情终端任务清单.md)
