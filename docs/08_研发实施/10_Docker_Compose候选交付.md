# Docker Compose 候选交付

## 候选交付基线

下表保留各轮候选与既有部署的证据。2026-12-24 日常实例构建及真源短窗观测见 [开发进度](00_开发进度.md#当前进度--2026-12-24)。

| 对象 | 状态 |
|---|---|
| 2026-12-17 日常实例 | `talon-local:1.0-preview-local.42-review.1`，项目 `talon`，`127.0.0.1:18760`，卷 `talon_talon_data`，活动目录 `/data/workspace-local-042`。当时容器健康，现货实时行情和 BTC 闭合分钟 K 线补采已验证，永续 REST 返回 `403` |
| `.14` 交付 ZIP | SHA-256 `f8eec8e4790a986620a45b8f5282182bd1cba9c3973b274498443446e638c31e`；此前已验证同机 Docker Desktop 导入、迁移 035 和历史新闻回读，并用合成 WebSocket 回放核验重启后的完整小时检查点 |
| `.15` | 此前的中间构建已生成 `bin/release/TALON-1.0-preview-docker.15-linux-amd64-compose.zip`，保留但不是验收候选，未部署 |
| 2026-12-17 源码核对 | 当时迁移已至 053。官方公告采集、策略 P2 → P1 升级、不可变策略版本操作、通知渠道启停和策略告警动作审计已进入接口验证。下方隔离演练和候选 ZIP 对应 036–039 |
| 合并候选 | `1.0-preview-compose`，未替换日常实例。见下方交付证据；不属于正式发布 |

`.14` 升级到 042 时保留了旧目录 `/data/workspace-trade-checkpoint`、旧镜像和完整恢复点 `talon-20261215T073024Z-HQMF4NUAQURCIRGTAZIUOWUFOI`。更早的 `/data/workspace-market-breadth` 及恢复点 `talon-20261215T054213Z-P5NNB3GBX2UVM22PVGGLDREIRK` 继续保留。

## 统一交付顺序

1. 完成开发范围和文档更新；集中运行 Go 测试、`go vet`、前端构建和 Compose 配置解析。无需做真实性能压测。
2. 在 Windows Docker Desktop 的 Linux 容器模式，使用单独项目、端口和命名卷验证已存在的旧目录升级到新目录。用隔离样本核对自选、新闻、策略、历史及新表；重建保留数据，回退时旧版只读旧目录或从恢复点还原到第三个目录。隔离环境不配置外部通知。
3. 一组改动只选一个明确的发布标签。`scripts/package-compose.ps1` 必须显式传入 `-Version`，并拒绝 `dev`。候选 ZIP、SHA-256 和镜像标识保留在 `bin/release/`，在本文登记证据和状态。不自动升级日常实例。

## 2026-12-15 · 同机离线迁移与回退

- 内部验证镜像 `talon-local:dev` 的 OCI manifest list 摘要为 `sha256:931a683416feb94a2b2ba97b336e6c261c8bb748dde4cd0cad17dcc202acf6c5`。Windows Docker Desktop Linux 容器模式，隔离项目 `talon-validation-d6d74af4`，回环端口 `57140`，独立命名卷 `talon-validation-d6d74af4_talon_data`，外部采集和外部通知关闭。
- 在隔离旧镜像 `.14` 的 `/data/legacy` 录入一条合成手工新闻。`dev` 从旧目录升级到 `/data/upgraded`，产生旧格式完整恢复点 `/data/legacy/backups/talon-20261215T063332Z-BANHU6WSMY5SI72IM6F2RGLJ6X`。升级及容器重建后，新闻 ID 和出处不变；报价质量、板块历史、新闻核验字段与自选新闻排行接口均可读。离线态正确报告行情来源不可用，无自选排行为空。
- 使用 `.14` 从恢复点还原到第三目录 `/data/rollback`，旧版健康且读到原新闻。演练结束后已停止隔离容器、保留其卷及恢复点。日常 `talon` 的原 `.14` 容器仍 `running healthy`，.env 与日常卷均未改动。未打包、未新增编号版。此次是单机离线迁移及读取演练，不代表真实行情覆盖、真实外部通知或独立主机通过。

## 2026-12-15 · 合并候选包

- 文件：`bin/release/TALON-1.0-preview-compose-linux-amd64-compose.zip`（9,256,548 字节）；同目录提供 `.zip.sha256`。ZIP SHA-256：`c071489bb1dafca8a4bdaa12b22cbbe633e549250faa0a900338bd07d2fa5c16`。
- 镜像：`talon-local:1.0-preview-compose`，`linux/amd64`，用户 `10001:10001`，OCI manifest list `sha256:35297d80b15c89ad8627d071dc048d97aaf320e02d3d701f7fa4b96f0b119df9`。与已验收的同批 `dev` 源码一致，嵌入的版本标识不同。
- 已将 ZIP 解压到新的本地审计目录，校验所有交付文件，执行 `docker load`，比对镜像标识并解析包内 Compose；确认回环绑定、外部通知配置为空。此次只做交付件核验，未启动候选容器或重复迁移演练。包内有 `DOCKER.md`、`ACCEPTANCE.md` 和长稳采样脚本；下一步是[现场验收](../09_测试与验收/03_Compose候选现场验收.md)。日常 `.14` 保留且健康。

## 不可用测试替代的验收

打包前只读核对：日常 `.14` 健康，但现货目录离线、永续目录 `HTTP 403`，两市场接收事件均为零。Fed、SEC、联合国、CISA 与 FOMC 日历已有就绪记录；这不证明独立报道印证或连续覆盖。合成或离线数据不能证明交易所真源、授权外发、独立 Windows 主机或 72 小时真源运行通过；双市场不可用时不启动正式长稳时钟。详见 [正式发布验收](../09_测试与验收/02_资源与正式发布验收.md) 和 [Windows Compose 部署手册](../10_部署与运维/04_Windows_Docker_Compose部署.md)。
