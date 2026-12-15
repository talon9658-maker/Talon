# REST、前端 WebSocket 与内部事件协议

[[03_Go与React工程边界]] · [[10_安全与隐私设计]] · [[05_实时事件驱动架构]]。这是建议 v1 契约，后续在代码库生成并校验 OpenAPI 与 WS 样例。路径以 `/api/v1` 为前缀，所有外部 ID 均为字符串，时间 UTC ms，金融金额/比例为无千分位十进制字符串。

## REST 资源

| 方法与路径 | 参数或请求体 | 响应重点 |
|---|---|---|
| GET `/health`、`/resources` | 当前用户会话 | 版本、live/ready、源水位、队列、存储与采样口径 |
| GET `/assets`、`/instruments` | q、kind、status、cursor、limit | 稳定 ID、规则版本、精度、上市期、监控状态 |
| GET `/quotes` | ids 或筛选器、sort、cursor | 行情、来源时间、质量、快照游标与有效市场数 |
| GET `/bars`、`/features` | instrument_id、from、to、interval、指标 IDs | 闭合与预览、覆盖区间、版本、缺口及下一页 |
| POST `/bars/backfill` | instrument_id、from、to、interval | 本机按需补采至多 500 桶，成功返回新缓存与显式缺口 |
| GET `/derivatives` | instrument_id（USDT 永续） | 最近 120 个 OI 数量与费率采样、采样时刻及质量 |
| GET `/anomalies` | 当前无参数 | 最近 100 条触发与恢复记录、阈值、基线、来源市场和规则版本 |
| GET `/anomaly-episodes` | 当前无参数 | 最近 30 个资产级事件，包含窗口、方向和原子证据 |
| GET `/news-events` | category、as_of | 最近 40 个事件与指定时点可见的出处版本 |
| GET `/news-sources` | 当前无参数 | 已接入来源及最后成功、下次采集时间和失败状态 |
| POST `/news-events/manual` | `title`、`url`、`category`、`published_at` | 保存可追溯的手动新闻，未知发布时间为 `0` |
| GET `/news-alerts` | 当前无参数 | 最近的去重站内情报提醒 |
| GET `/news-heat` | `asset_id`、可选 `as_of` | 只读 I38：当前 24h 去重重要度合计、30 个历史窗口与分位；覆盖不足分别标记，`total`/`percentile` 可为 `null` |
| POST `/news-events/{id}/direction-review` | `revision_id`、`review_id`（首次为空）、`direction`、`note` | 追加当前报道的人工方向核验；报道或核验已更新时返回 `409`，不覆盖旧记录 |
| GET `/anomaly-episodes/{id}/news` | 异动聚合 ID | 触发当时三个回看窗口的新闻证据及覆盖状态 |
| GET `/calendar`、`/calendar-reminders` | 日历可传 `as_of` | 日历修订视图及最近站内提醒 |
| PUT `/calendar/{key}` | 来源地区日期与时间、IANA 时区、`revision`、指标值及重要度 | 以版本校验创建、修订、取消手工事件 |
| GET `/trade-flow` | `instrument_id`、`window`（1h/4h/24h）、`as_of`、可选 `compare=previous` | 采集覆盖、净额、UTC 日 CVD、价格箱及价值区域；请求对比时额外返回 `profile_migration` |
| GET `/depth`、`/contract-analysis` | `instrument_id` | 新鲜盘口、覆盖带、基差、OI 数量变化、持仓比和同窗成交背离 |
| GET `/radar` | 当前无参数 | L3+ 排序样本、分数、因子覆盖及 M02/M07 证据；`intensity` 返回 I41 窗口、分数、并列最高因子、各因子当前值/分位/有效样本，`intensity_coverage` 统计可排序条目 |
| GET `/anomalies/{id}/analysis` | 原子触发 ID | 当时冻结的成交、永续与盘口特征，有缺项时保留空字段 |
| GET `/anomalies/{id}/followup` | 原子触发 ID | 独立后续摘要，`pending`、`awaiting_capture`、`sealed`、`not_recorded`；只读，不触发采集 |
| GET `/market-breadth` | 无 | `state` 表示当前可判定性，`latest` 为最近扫描分母与方向计数，`data` 为最多 30 条冻结的市场同向摘要；双市场任一失效时历史还可看，但不是实时判断 |
| GET `/quote-quality-incidents` | 无 | 现货、永续的目录和流故障记录，未恢复优先，最多 50 条；返回白名单状态及 HTTP 码，不返回网络异常原文 |
| POST `/strategies/preview` | `tree`、可选 `instrument_ids` 和 `as_of` | 只读条件求值，最多 20 个交易对，每个节点返回真、假或未知及指标证据 |
| GET `/strategy-templates`、`/strategies` | 当前无参数 | 首批模板与当前策略版本 |
| GET `/strategy-indicators` | 当前无参数 | 已注册指标的量纲、允许市场与周期，供策略编辑表单使用 |
| POST `/strategies`、PUT `/strategies/{id}` | 名称、条件树、修订号及生命周期动作 | 保存不可变版本，编辑或恢复创建新草稿 |
| GET `/strategies/{id}/versions` | 策略 ID | 历史定义、SHA-256 和创建时间 |
| PUT `/strategies/{id}/mute/{minutes}` | `0` 解除静默，`1`–`1440` 分钟 | 只控制站内发送 |
| GET `/strategy-signals`、`/strategy-signals/{id}/tracks` | 可指定单条信号查看到期任务 | 命中时点、版本、冻结证据、送达及追踪覆盖 |
| PUT `/strategy-alerts/{id}/ack` | 站内提醒 ID | 幂等确认 |
| GET `/notification-channels`、`/strategy-signals/{id}/deliveries` | 可查询指定信号的外部投递 | 配置状态、投递结果及尝试次数 |
| GET `/strategy-review` | 当前无参数 | 按策略版本、模式与期限汇总复盘覆盖、收益及基准 |
| GET/PUT `/strategy-signals/{id}/feedback` | 信号 ID、标记、备注 | 独立保存人工评估 |
| GET `/system`、POST `/system/backups?scope=full\|core` | 本地操作；备份默认 `full` | 运行资源、空间保护状态、最近的 `archive_compaction` 审计摘要及一致性备份结果 |

`GET /system` 的 `process` 是 TALON 进程计数，CPU 为两次 Windows 进程累计 CPU 时间的差值除以采样时长与逻辑处理器数，不等于整机实际利用率；首次或不支持时返回 `null`。`websocket` 统计本地工作台连接、订阅及容量拒绝。`quote_pipeline` 按市场返回流状态、更新与忽略数、断开数，以及最近约一分钟的接收至内存更新 P99 上界及批次数（无样本为 `null`）。`queues` 是未过期站内/外部待送、外部发送中及超过一分钟结算宽限的未完成追踪。`disk_growth_24h` 给出接近 24 小时、可能为负的净字节变化和实际窗口；没有合格基准时为 `null`。

`profile_migration` 记录 I22 版本、上一等长窗口 `[from,to)`、可查得的分钟覆盖、箱宽和 POC。`rate` 为 `POC_current/POC_previous-1`；`status` 为 `OK` 时才有值，`CURRENT_UNAVAILABLE`、`PREVIOUS_UNAVAILABLE`、`INCOMPATIBLE_BINS` 不用零填充。两个窗口均使用同一交易对、同一 `as_of` 水位。未请求对比时不读取上一窗口。

行情源健康的 `stream_at` 为最近流批次接收时间；`quote_at` 为当前连接中最近被应用的报价事件时间。重复、非目录、未来报价都不会延长新鲜度。`/health.market` 的 `online` 需要两市场各有 30 秒内的新鲜应用报价，不等于连接已打开。质量事件的 `ended_at` 和 `end_state` 区分实际恢复与故障原因变化；`ended_at=null` 表示尚未确认恢复。

异动后续摘要从触发的 `available_at` 向上取整到分钟，取后续 5 个完整分钟。价格与成交覆盖独立，`as_of` 为窗尾加一分钟，晚到数据不计入。OI 与费率以窗口末端之前三分钟内的同合约样本为限。盘口是 `as_of` 后最多 15 秒内结算时读取的已采快照，独立携带观测和可用时间；不是窗口末端盘口，也不从重启后的当前盘口回填。`sealed` 不等于覆盖完整，未存样本不回补。

`/strategy-templates` 另列验收示例 `T05-06`。`quote_volume.rolling` 和 `I02.range_rolling` 使用小时线而不改变旧指标自然周期；`I17.large_positive_buckets` 返回最近三个不重叠 5m 桶中净额为正的桶数，缺任一桶或阈值返回未知；`I10.volume_q95_met` 返回 0/1，解释字段 `observation.reference` 保存实际金额、Q95 门槛及样本数。该指标与使用并列中位法的 `I10.volume_rank` 不同。

事件详情的 `revision_id` 与 `direction_review` 按 `as_of` 返回。方向可为 `positive`、`negative`、`neutral` 或 `unknown`；`note` 不能为空且最多 480 UTF-8 字节。核验不发送通知、不触发补采。`confirmed_negative_news` 在 24h 跟踪源覆盖完整且相关方向明确时，按事件去重统计人工确认负面且重要度 ≥70 的条目，附事件编号。任何源覆盖不足、相关报道仍待核验或达到扫描上限时均返回 `UNKNOWN`。雷达的 `news_impact_state` 说明是否能使用新闻因子。

信号的 `recovered_at` 是规则首次确认失效的判定时间，新增 `recovered_cutoff_at` 和 `recovery_evidence`，旧记录不补造这两项。追踪的 `path_version=1` 提供 I45 路径：`mfe_bar_open_at`、`mae_bar_open_at` 指极值首次出现的分钟桶；`reversal_at` 指首次收盘穿越锚点的闭合边界，`reversal_direction` 为 `above` / `below`。只有 `status=covered` 且 `path_version=1` 时，无反转时点才表示完整窗口未检出；待结算或旧结果为 `path_version=0`。

`archive_compaction` 返回最近任一归档层成功切换的源/目标周期、时间范围、删除行数、节省字节及待清理标志；保留 `minute_compaction` 作为最近一条 1m → 5m 专用摘要。各自没有记录时为 `null`。

`GET /system/archive-preview` 只读，返回当前时间、写入余量限制及各档普通/重点保留天数。每档最多检查一个到期分片：无到期样本为 `null`；原分片缺失或校验失败标为 `unreadable`。通过检查时返回拟降采样行、保留原因及新增粗桶数；分片大小不是预计净节省。若后台正在切换归档、另一预览正在执行或检查超时，返回 503，不排队等待。

`GET /news-events/{id}?as_of=<UTC 毫秒>` 读取单条新闻聚合在该时点已采集的版本；若尚未可见则返回 404。`GET /news-events/{id}/anomalies` 接受同样的 `as_of`，只关联已发布且已采集、在发布时间起 24 小时内触发的已记录异动，对每次异动使用其开始时已知的新闻修订。返回 `related`、`no_recorded_match` 或 `published_time_unknown`，以及扫描/展示截断标志。匹配依据为标的或宏观主题，不表示价格因果。记录中的 `instrument_id`、`observed_at`、`as_of` 可用于只读 `/bars` 和 `/features` 历史切片。

`GET /news-alerts` 含 `rule`（`S022` 或 `news.important`）及 `monitor_count`（本事件曾创建的申请数，不是实时订阅数）。`GET /monitor-pool` 的 `sources` 可含 `news`，表示当前有效的新闻 L3 申请。请求期限两小时，每条最多三个标的、同时最多八个标的；人工锁定优先，同标的已有新闻申请不重复续期，实际分配仍受监控池容量约束。

`PUT /watch-batch` 接收 `watched` 和 `items`（1–50 个含 `asset_id`、`revision` 的对象）。数据库以资产为单位、跨现货及永续共享自选。修订冲突返回 409，任一条不存在返回 404；整批均不落库。重复标的、缺字段或超量返回 400。成功返回每个资产确认后的状态及修订号；重复设置同一状态不会增加修订。

`GET /strategies/{id}/export` 下载已保存的当前版本，格式为 `talon.strategy`（`schema: 1`）。`POST /strategies/import` 接受最多 64 KiB 的该格式并返回保存的草稿（HTTP 201）。静态范围使用平台、市场类别、交易对符号和资产键，不使用源数据库的整数 ID；目的地缺少任何映射时整份拒绝。未知字段、运行状态、凭据引用和投递配置不属于格式。导入不激活规则，也不覆盖同名草稿。
| GET `/monitor-pool` | 当前无参数 | 各资产申请等级、容量分配、人工锁定及两市场采样目标数 |
| PUT `/monitor-pool/{asset_id}/{level}` | `2`–`4` 固定等级，`1` 取消人工固定 | 返回人工等级，其他来源的采集申请继续有效 |
| PUT `/watch/{asset_id}` | pool、pinned、monitor_status、revision | 生效池、等待原因、最新 revision |
| GET `/radars/{kind}`、`/episodes` | as_of、window、scope、cursor | 排名、分母、指标解释、成员引用 |
| GET `/news-events`、`/calendar` | asset_id、category、from、to | 版本、出处、发布时间、可用时间、覆盖状态 |
| POST `/strategies`、`/strategies/{id}/versions` | name、definition、base_revision | 草稿/不可变版本 ID、哈希、诊断 |
| POST `/strategies/{id}/preview`、`/strategies/{id}/activate` | version、scope、mode | 各条件值及原因；预览无副作用，启用需确认 |
| GET `/signals/{id}`、`/signals/{id}/tracks` | 信号标识 | 证据、阈值、缺失、到期与结果 |
| GET `/alerts`、POST `/alerts/{id}/actions` | action=ack/mute/ignore/resolve、until、revision | 操作状态与条件状态分离 |
| POST `/jobs`、GET `/jobs/{id}` | allowlisted kind、范围、预算 | 202 + job_id，进度、失败、取消原因 |
| GET `/sources`、PUT `/channels/{id}` | 非敏感配置、secret_ref | 来源健康、渠道掩码；密钥不可读回 |

默认 limit 50，最大 500；`from` 含、`to` 不含；分页使用稳定排序键与 ID，游标绑定筛选与快照。新建返回 201，异步任务 202。写操作校验同源会话、修订号及 `Idempotency-Key`，同键同体返回原结果，不同体 409。错误包含 `code/message/field?/retry_after_ms?/request_id`：400 格式、401/403 身份、404 不存在、409 冲突、422 语义、429 限流、503 未就绪。成功但数据不全使用 200 + quality，不把未知编码成 0。

```json
{
  "request_id":"demo-001", "as_of":1797206400000,
  "data":[{"instrument_id":"17","last":"1.25","change_24h":"0.031","quality":"OK"}],
  "meta":{"epoch":"boot-a","seq":120,"next_cursor":null,"coverage":{"valid":1,"expected":1}}
}
```

## 浏览器实时协议

同源 `/ws/v1`，连接通过后 hello 返回 schema、epoch 和心跳间隔。客户端 `subscribe` 携带订阅 ID、主题和市场集。服务端发送基线 snapshot，然后增量 delta，或以 REST 的 epoch/seq 续接；序号以同一订阅视图为范围，**不是交易所更新 ID**。视图筛选或聚合变更开新订阅。支持 `unsubscribe`、`ping/pong`、`resync_required`、`error`。

```json
{"op":"subscribe","subscription":"main","topic":"quotes","ids":["17"],"resume":{"epoch":"boot-a","seq":120}}
```

```json
{"op":"delta","subscription":"main","epoch":"boot-a","prev_seq":120,"seq":121,"sent_at":1797206400500,"data":[{"instrument_id":"17","last":"1.26","quality":"OK"}]}
```

最新值成批推送，未出现字段保持不变，显式 null 清除旧值。若 `prev_seq` 不连续、epoch 改变或重放缓存过期，标记过期、重新拉基线、切换新游标。重复帧不重复渲染。告警和信号以持久 ID 反查，前端漏帧不造成业务丢失。心跳超时退避重连；浏览器未订阅时不生成专用展示增量。

行情 `source.stream_at` 是最近收到有效格式的实时批次时间，`source.quote_at` 是当前连接最近接受的目录内报价的交易所观测时间。行情订阅的 `quote_fresh` 由服务器判定：连接在线，观测时间不晚于评估时刻且不早于 30 秒前。不因 REST 快照或重复报价而刷新；从新鲜变为过期时，即使没有行变化也发送增量。只读 `GET /quote-quality-incidents` 最多返回 50 条目录及实时报价流事件，未关闭记录优先；`end_state` 为 `changed` 或 `recovered`，未结束时为空且 `ended_at: null`。

## 内部事件信封

`event_id, schema, kind, venue_id, instrument_id?, source_id, source_seq?, event_at, received_at, available_at, trace_id, parent_id?, mode, quality, payload`。新闻另有 `published_at?`；不可靠时不改原值。事件类型分 `market.trade/market.bar_closed/book.gap/feature.ready/news.revised/anomaly.detected/signal.created/alert.enqueued/track.matured`。来源 ID 和本地事件 ID 分离，去重键由具体流规定。版本不兼容进入隔离和质量告警，不将错误流转成正常空数据。
