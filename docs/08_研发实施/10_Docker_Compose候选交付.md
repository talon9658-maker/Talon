# Docker Compose 候选交付

## 当前基线

| 对象 | 状态 |
|---|---|
| 日常实例 | 上次已验证为 `talon-local:1.0-preview-docker.14`，项目 `talon`，`127.0.0.1:18760`，卷 `talon_talon_data`，活动目录 `/data/workspace-trade-checkpoint` |
| `.14` 交付 ZIP | SHA-256 `f8eec8e4790a986620a45b8f5282182bd1cba9c3973b274498443446e638c31e`；此前已验证同机 Docker Desktop 导入、迁移 035 和历史新闻回读，并用合成 WebSocket 回放核验重启后的完整小时检查点 |
| `.15` | 中间开发构建，不是验收候选，不用于日常实例 |
| 当前源码 | 默认 `dev` 标签；包含迁移 036。源码测试结果不代表已打包或已部署 |

此前 `.14` 升级保留了旧目录 `/data/workspace-market-breadth` 及恢复点 `talon-20261215T054213Z-P5NNB3GBX2UVM22PVGGLDREIRK`。保留已有目录、卷、镜像和旧包；不为清理候选数而删除恢复依据。

## 统一交付顺序

1. 完成开发范围和文档更新；集中运行 Go 测试、`go vet`、前端构建和 Compose 配置解析。无需做真实性能压测。
2. 在 Windows Docker Desktop 的 Linux 容器模式，使用单独项目、端口和命名卷验证已存在的旧目录升级到新目录。用隔离样本核对自选、新闻、策略、历史及新表；重建保留数据，回退时旧版只读旧目录或从恢复点还原到第三个目录。隔离环境不配置外部通知。
3. 一组改动只选一个明确的发布标签。`scripts/package-compose.ps1` 必须显式传入 `-Version`，并拒绝 `dev`。候选 ZIP、SHA-256 和镜像标识保留在 `bin/release/`，在本文登记证据和状态。不自动升级日常实例。

## 不可用测试替代的验收

上次日常实例观测：Binance 现货 `unexpected EOF`、永续 `HTTP 403`。合成或离线数据不能证明交易所真源、授权外发、独立 Windows 主机或 72 小时真源运行通过。详见 [正式发布验收](../09_测试与验收/02_资源与正式发布验收.md) 和 [Windows Compose 部署手册](../10_部署与运维/04_Windows_Docker_Compose部署.md)。
