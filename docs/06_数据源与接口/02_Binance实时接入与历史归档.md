# Binance 现货、永续及历史归档

来源及版本风险见 [[01_免费数据源与能力评估]]。按 `venue+kind+symbol` 解析，外部 URL、流路径、限流权重按官方当前目录配置。公开市场数据不申请交易权限。

现货使用 Binance 的 `data-api.binance.vision` 和 `data-stream.binance.vision` 公共数据端点。目录请求带 `showPermissionSets=false`，保留完整交易对及过滤规则。全市场实时现货使用 `!miniTicker@arr`，按滚动 24 小时开盘价与最新价计算涨跌幅。永续继续使用 USDⓈ-M 独立目录和行情流。

| 数据 | 现货 REST | USDⓈ-M REST | 使用注意 |
|---|---|---|---|
| 交易规则 | `/api/v3/exchangeInfo` | `/fapi/v1/exchangeInfo` | 过滤报价、状态、合约类型；精度以 filters 的步长为准 |
| 24h | `/api/v3/ticker/24hr` | `/fapi/v1/ticker/24hr` | 可全市场初始化，记录滚动窗口截止，不频繁全拉 |
| 最优报价 | `/api/v3/ticker/bookTicker` | `/fapi/v1/ticker/bookTicker` | 双边价格数量，不是完整深度 |
| K 线 | `/api/v3/klines` | `/fapi/v1/klines` | 按 symbol、interval、startTime、endTime 分页，校验闭合时间和粒度 |
| 深度基线 | `/api/v3/depth` | `/fapi/v1/depth` | 按标的，记录 lastUpdateId 和覆盖边界 |
| 聚合成交 | `/api/v3/aggTrades` | `/fapi/v1/aggTrades` | 以聚合 ID 去重；实时 ID 缺口不超过 1000 个时按 `fromId` 有界回补并顺序重放。较大缺口、限流或回补不完整保留 GAP；不能与逐笔合并统计单笔大小 |
| OI 与标记 | 不适用 | `/fapi/v1/openInterest`、`/fapi/v1/premiumIndex` | OI 逐个标的，标记/指数/费率字段分开 |
| 历史费率 | 不适用 | `/fapi/v1/fundingRate` | 只用已发布结算记录评历史 |

统计接口前缀 `/futures/data/`：`openInterestHist` 的 OI 数量与名义价值分别保留；`topLongShortAccountRatio` 与 `topLongShortPositionRatio` 为大户组内账户/仓位口径；`globalLongShortAccountRatio` 全体，`takerlongshortRatio` 主动方向。周期按源支持表配置，不能插值伪装为秒级数据。

## 实时流和重建

1. 首次拉规则和快照，按层级订阅 ticker、kline、aggTrade、depth、永续 markPrice。全市场变化数组可能只含更新的 symbol，未出现不代表退市。最新成交 `p/q` 与累计 24h 值不重复累加；`m=true` 买方挂单，判主动卖。
2. 先缓存 diff 深度，再拉 REST。现货丢弃 `u≤lastUpdateId`，首个保留事件须包含 `lastUpdateId+1`；随后忽略旧更新，新 `U>本地u+1` 则重建。永续按独立协议丢弃 `u<lastUpdateId`，首包满足 `U≤lastUpdateId≤u`，之后核对 `pu=前一u`。两者均为价位的**绝对数量**，0 删除，未覆盖深度不外推。桥接失败清空重拉并标 GAP。实施前用两市场官方当前样本分别回放。
3. 行情重连使用带抖动指数退避，订阅批次按上游限制调度，响应 429 尊重 Retry-After，明确禁止/不可用时停止相关任务并显示原因。连接轮换按当前上游规则提前执行；新旧重叠按事件 ID 去重。
4. 合约标记价、指数、最新成交、现货中间价区分。`1000` 等前缀不靠截字符串合并，确认面值与映射后再算价差。合约状态、报价资产、保证金资产和 `PERPETUAL` 分别校验。

## 历史补采

官方 Data Vision 路径 `data/spot/{daily,monthly}/klines` 与 `data/futures/um/{daily,monthly}/klines`，另外按目录检查 `metrics`、`bookDepth`、`aggTrades`。示例：[BTCUSDT metrics](https://data.binance.vision/data/futures/um/daily/metrics/BTCUSDT/BTCUSDT-metrics-2023-01-01.zip) 包含 OI、金额、两种大户比、全体比、主动成交比；[bookDepth](https://data.binance.vision/data/futures/um/daily/bookDepth/BTCUSDT/BTCUSDT-bookDepth-2023-01-01.zip) 为百分比档聚合，不可重建逐档。

按需下载缺口，先查历史起点和可用目录，校验官方校验和（若提供）、文件大小与列名。按数据集和日期确认毫秒/微秒单位，特别注意现货归档时间精度变化；与 UTC 日期、市场上市时间和 REST 重叠样本交叉校验。记录来源、粒度、发布时间和实际下载时点。日/月重叠先去重，冲突隔离。缺失文件不记作零成交。见 [[05_Parquet分区与历史查询]]。

### 现货盘口补采

正式风险分的盘口因子使用 Binance 现货中间价下方 1% 内的买盘挂单金额，比较当前值与过去 5 分钟的中位数，并与近 30 天至少 648 个有效历史小时比较。每个已结束的小时最多计一个样本。当前实时盘口仍须能够计算该指标。

抽查 HOMEUSDT 的 2026-12-24 UTC 归档时，Binance 现货 aggTrades 和 USDⓈ-M 永续 bookDepth 文件可访问，现货 bookDepth 路径返回 404。现货成交记录缺少未成交的挂单及撤单，永续盘口对应另一个订单簿。盘口补采需要同一现货交易对的历史订单簿快照及连续增量，或已按相同口径计算的高频深度序列。第三方归档需要另行确认交易对、日期、档位覆盖和读取权限。

在「数据中心 → 现货盘口补采」选择交易对、填写数据来源并导入 UTF-8 CSV。当前入口接收已整理好的深度序列。单个文件最大 24 MiB，拆分文件时可在下一文件开头保留前 5 分钟的有效采样，帮助预热第一个小时。

| CSV 列 | 填写规则 |
| --- | --- |
| `venue,market,symbol` | 依次填写 `binance`、`SPOT`、所选交易对，例如 `HOMEUSDT` |
| `observed_at_ms` | UTC Unix 毫秒，严格递增。高频数据最多每秒采用一个样本 |
| `covered` | 当时订单簿两侧均覆盖中间价 ±1% 时填 `true`，覆盖不足时填 `false` |
| `bid_1pct_usdt` | 覆盖时填中间价下方 1% 内买单的价格乘数量之和（USDT），覆盖不足时留空 |

表头为 `venue,market,symbol,observed_at_ms,covered,bid_1pct_usdt`。间隔超过 15 秒或覆盖不足会重新预热 5 分钟窗口。导入仅写入最近 30 天已结束且缺失的小时，保留原有样本并记录观测时间、导入可用时间与来源。因此，导入样本不会出现在导入之前的评分查询中。页面报告文件中的有效小时、新增小时及当前总覆盖。
