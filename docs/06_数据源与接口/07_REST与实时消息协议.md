# REST、前端 WebSocket 与内部事件协议

[[03_Go与React工程边界]] · [[10_安全与隐私设计]] · [[05_实时事件驱动架构]]。这是建议 v1 契约，后续在代码库生成并校验 OpenAPI 与 WS 样例。路径以 `/api/v1` 为前缀，所有外部 ID 均为字符串，时间 UTC ms，金融金额/比例为无千分位十进制字符串。

当前源码路由、请求参数、会话初始化及调用示例见 [后端接口使用手册](08_后端接口使用手册.md)。

## REST 资源

| 方法与路径 | 参数或请求体 | 响应重点 |
|---|---|---|
| GET `/session` | 请求头 `X-Talon-Session: 1` | 进程生命周期内有效的会话 Cookie、CSRF 令牌 |
| GET `/health` | 无 | 版本、live/ready、双市场与源水位 |
| GET `/resources` | 无 | 与 `/system` 相同的存储、队列、资源及采样诊断 |
| GET `/assets` | 可选 `q`、`kind`、`status`、`cursor`、`limit` | 按资产 ID 分页，跨市场去重，返回资产键、代号、自选及修订。市场和状态须在同一交易对匹配 |
| GET `/instruments` | 可选 `q`、`kind`、`status`、`cursor`、`limit` | 按交易对 ID 分页，返回稳定 ID、规则版本、精度、状态、自选及修订。`q` 按代号或交易对符号包含匹配 |
| GET `/quotes` | 必填 `kind`，可选 `ids`（逗号分隔，最多 100 项）或 `q`、`status`，以及 `sort`、`cursor`、`limit` | 默认按交易对 ID 升序，显式 `sort` 启用固定快照。`coverage.expected` 为本页匹配的目录条数，`coverage.valid` 为其中质量为 `OK` 的报价数 |
| GET `/bars`、`/features` | `instrument_id`、`from`、`to`、`interval`、可选 `as_of`；`/features` 另支持 `ids` | K 线覆盖和缺口。指标只计算已闭合的可见数据，返回指标、查询水位和预热起点 |
| POST `/bars/backfill` | instrument_id、from、to、interval | 本机按需补采至多 500 桶，成功返回新缓存与显式缺口 |
| POST `/jobs` | `Idempotency-Key`，JSON `kind: "bar_backfill"`、`instrument_id`（字符串）、`interval`、`from`、`to` | 返回 202、`job_id` 和任务快照，最多 10080 根已闭合 K 线 |
| GET `/jobs/{id}`、POST `/jobs/{id}/cancel` | 任务 ID | 查询或取消补采，返回进度游标、缺口数、状态、重试时间及错误原因 |
| GET `/derivatives` | `instrument_id`（USDT 永续），可选 `as_of`、`limit`（1–120） | 返回指定水位之前可见的 OI 数量与费率采样，分别标记字段新鲜度 |
| GET `/anomalies` | 当前无参数 | 最近 100 条触发与恢复记录、阈值、基线、来源市场和规则版本 |
| GET `/anomaly-episodes` | 当前无参数 | 最近 30 个资产级事件，包含窗口、方向和原子证据 |
| GET `/anomaly-episodes/{id}` | 聚合 ID，可选 `as_of`（UTC ms） | 返回水位内可见的原子触发和恢复证据；未知或当时尚不可见的聚合返回 404 |
| GET `/anomaly-alerts` | `cursor`、`limit`（默认 50，最大 100） | 按 ID 倒序分页，提供聚合、触发、级别、确认时间和当时的量价证据 |
| PUT `/anomaly-alerts/{id}/ack` | 站内异动提醒 ID | 幂等确认，返回首次确认时间 |
| GET `/news-events` | `category`、`as_of`、`asset_id`、`from`、`to` | 最近 40 个事件及可见出处版本。资产筛选匹配明确提及，时间范围按发布时间，候选或结果截断时标为 `truncated` |
| GET `/news-sources` | 当前无参数 | 已接入来源及最后成功、下次采集时间和失败状态；不返回底层网络或解析错误文本 |
| GET `/sources` | 无 | 行情目录与流、新闻与日历来源状态，省略底层错误原文，并标记采集总开关 |
| POST `/news-events/manual` | `title`、`url`、`category`、`published_at` | 保存可追溯的手动新闻，未知发布时间为 `0` |
| GET `/news-alerts` | 当前无参数 | 最近的去重站内情报提醒 |
| GET `/news-heat` | `asset_id`、可选 `as_of` | 只读 I38：当前 24h 去重重要度合计、30 个历史窗口与分位；覆盖不足分别标记，`total`/`percentile` 可为 `null` |
| POST `/news-events/{id}/direction-review` | `revision_id`、`review_id`（首次为空）、`direction`、`note` | 追加当前报道的人工方向核验；报道或核验已更新时返回 `409`，不覆盖旧记录 |
| GET `/anomaly-episodes/{id}/news` | 异动聚合 ID | 触发当时三个回看窗口的新闻证据及覆盖状态 |
| GET `/calendar`、`/calendar-reminders` | 日历可传 `as_of`、`asset_id`、`category`、`from`、`to` | 先取可见修订，再按计划时刻过滤。只公布日期的条目不参加时间范围过滤 |
| GET `/calendar/{source}/{key}` | 来源（`manual` 或 `fomc`）、事件键，可选 `as_of`（UTC ms） | 返回该时点可见的单条日历修订；无效来源或水位为 400，未存在或当时不可见为 404 |
| PUT `/calendar/{key}` | 来源地区日期与时间、IANA 时区、`revision`、指标值及重要度 | 以版本校验创建、修订、取消手工事件 |
| GET `/trade-flow` | `instrument_id`、`window`（1h/4h/24h）、`as_of`、可选 `compare=previous` | 采集覆盖、净额、UTC 日 CVD、价格箱及价值区域；请求对比时额外返回 `profile_migration` |
| GET `/depth`、`/contract-analysis` | 必填 `instrument_id`，可选 `as_of`（UTC ms） | 实时盘口及覆盖带；历史盘口返回 `HISTORICAL_UNAVAILABLE`，不泄漏当前缓存。合约联动返回交易对映射、基差、OI 与费率质量、多空比、同窗成交覆盖与背离 |
| GET `/radar` | 当前无参数 | L3+ 排序样本、分数、因子覆盖及 M02/M07 证据；`intensity` 返回 I41 窗口、分数、并列最高因子、各因子当前值/分位/有效样本，`intensity_coverage` 统计可排序条目 |
| GET `/radars/{kind}` | `kind` 为 `flow`、`oi`、`opportunity`、`risk` 或 `intensity`。可用 `scope`、`window`、`as_of`、`limit`、`cursor` | 后端排名、目标分母、可排名数量及因子。过期快照或游标与查询不匹配时返回 409 |
| GET `/anomalies/{id}/analysis` | 原子触发 ID | 当时冻结的成交、永续与盘口特征，有缺项时保留空字段 |
| GET `/anomalies/{id}/followup` | 原子触发 ID | 独立后续摘要，`pending`、`awaiting_capture`、`sealed`、`not_recorded`；只读，不触发采集 |
| GET `/market-breadth` | 无 | `state` 表示当前可判定性，`latest` 为最近扫描分母与方向计数，`data` 为最多 30 条冻结的市场同向摘要；双市场任一失效时历史还可看，但不是实时判断 |
| GET `/quote-quality-incidents` | 无 | 现货、永续的目录、报价、主动成交和盘口质量记录，未关闭优先，最多 100 条；不返回网络异常原文 |
| POST `/strategies/preview` | `tree`、可选 `instrument_ids` 和 `as_of` | 只读条件求值，最多 20 个交易对，每个节点返回真、假或未知及指标证据 |
| GET `/strategy-templates`、`/strategies` | 当前无参数 | 分别返回内置预警模板（含 T05-06 示例）和预警规则当前版本。 [内置预警模板库](../03_指标与策略/09_内置预警模板库.md) |
| GET `/strategy-indicators` | 当前无参数 | 已注册指标的量纲、允许市场与周期，供预警规则编辑表单使用 |
| POST `/strategies`、PUT `/strategies/{id}` | 名称、条件树、修订号及生命周期动作 | 保存不可变版本，编辑或恢复创建新草稿 |
| GET `/strategies/{id}/versions` | 策略 ID | 历史定义、SHA-256 和创建时间 |
| POST `/strategies/{id}/versions` | `definition`、`base_revision`、可选名称 | 以修订校验创建新草稿版本；冲突返回 409 |
| POST `/strategies/{id}/preview` | 已保存的 `version`、可选 `instrument_ids` 与 `as_of` | 对指定不可变版本执行最多 20 个标的的只读预览，响应附版本号和 SHA-256 |
| POST `/strategies/{id}/activate` | `version`、`revision`、`mode`（`observation` 或 `strict`）、正式启用须 `confirmed: true` | 仅允许启用当前定义版本；过期版本或修订返回 409，不补跑历史窗口 |
| PUT `/strategies/{id}/mute/{minutes}` | `0` 解除静默，`1`–`1440` 分钟 | 只控制站内发送 |
| GET `/strategy-signals` | 可选 `limit`（1–100，默认 100）、`cursor`；复盘筛选同时传 `rule_id`、`version`、`mode`（`observation` 或 `strict`） | 按信号 ID 倒序返回命中与评估时点、交易对和资产 ID、市场、版本、冻结证据及送达状态；`next_cursor` 为空表示已到末页 |
| GET `/strategy-signals/{id}` | 信号 ID，可选 `as_of`（UTC ms） | 返回信号在水位内可见的冻结证据、恢复、站内送达状态及确认时间；未来信号为 404，ID 或水位格式错误为 400 |
| GET `/strategy-signals/{id}/tracks` | 信号 ID | 到期任务、追踪覆盖、收益及基准 |
| GET/POST `/strategy-signals/{id}/track-backfills` | GET `limit`、`cursor`。POST `horizon_ms`、`as_of` | 查看或创建指定信号和已有期限的研究补算。首次持久化返回 201，同一数据水位重试返回同一条结果和 200 |
| PUT `/strategy-alerts/{id}/ack` | 站内提醒 ID | 幂等确认 |
| GET `/alerts/{id}` | 站内策略提醒 ID | 返回提醒操作状态与关联信号的冻结触发、恢复证据；无效 ID 为 400，未知提醒为 404 |
| GET `/alerts/{id}/actions` | 站内策略提醒 ID；可选 `limit`（1–100，默认 50）、`cursor` | 按动作 ID 倒序分页返回确认、忽略、处理完成和静默历史及修订号，不覆盖既往动作 |
| GET `/alerts` | 可选 `limit`（1–100，默认 50）、`cursor` | 按站内策略提醒 ID 倒序分页，返回对应信号、市场、条件状态、人工动作及 `revision` |
| POST `/alerts/{id}/actions` | `action`（`ack`、`ignore`、`resolve`、`mute`）、`revision`，仅 `mute` 要求 `until`（未来 24 小时内的 UTC ms） | 独立记录确认、忽略、处理完成和静默；修订冲突返回 409，未知提醒返回 404 |
| GET `/notification-channels`、PUT `/channels/{id}`、`/strategy-signals/{id}/deliveries` | 渠道启停提交当前 `revision`；可查询指定信号的外部投递 | 配置状态、修订号、投递结果及尝试次数；未配置渠道启用返回 422，并发修订返回 409 |
| GET `/strategy-review` | 可选 `sample_group`（`opportunity`、`risk`、`news`、`unclassified`）、`as_of`（UTC ms）及 `origin`（`live` 默认、`backfill`） | 按策略版本、模式、样本分类与期限汇总覆盖、收益及基准，响应附查询水位及来源 |
| GET/PUT `/strategy-signals/{id}/feedback` | 信号 ID；PUT 提交标记和备注 | GET 返回最近一次人工评估，无记录时返回 `unreviewed`；PUT 追加评估记录，不修改冻结信号证据 |
| GET `/system`、POST `/system/backups?scope=full\|core` | 本地操作；备份默认 `full` | 运行资源、空间保护状态、最近的 `archive_compaction` 审计摘要及一致性备份结果 |

`GET /system` 的 `process` 是 TALON 进程计数，CPU 为两次 Windows 进程累计 CPU 时间的差值除以采样时长与逻辑处理器数，不等于整机实际利用率；首次或不支持时返回 `null`。`websocket` 统计本地工作台连接、订阅及容量拒绝。`quote_pipeline` 按市场返回流状态、更新与忽略数、断开数，以及最近约一分钟的接收至内存更新 P99 上界及批次数（无样本为 `null`）。`queues` 是未过期站内/外部待送、外部发送中及超过一分钟结算宽限的未完成追踪。`disk_growth_24h` 给出接近 24 小时、可能为负的净字节变化和实际窗口；没有合格基准时为 `null`。

`profile_migration` 记录 I22 版本、上一等长窗口 `[from,to)`、可查得的分钟覆盖、箱宽和 POC。`rate` 为 `POC_current/POC_previous-1`；`status` 为 `OK` 时才有值，`CURRENT_UNAVAILABLE`、`PREVIOUS_UNAVAILABLE`、`INCOMPATIBLE_BINS` 不用零填充。两个窗口均使用同一交易对、同一 `as_of` 水位。未请求对比时不读取上一窗口。

`/contract-analysis` 查历史时按 `as_of` 选择当时已观测的交易规则和市场状态，并按水位读取持仓、费率、多空比和已闭合成交分钟。历史盘口标为 `HISTORICAL_UNAVAILABLE`，此时无基差。只有双边均覆盖同一完整 5 分钟窗时才报告是否背离，响应始终给出窗口和各侧有效分钟数。

`/radars/{kind}` 默认查询跨市场合并榜 `all`，也可查 `SPOT` 或 `USDT_PERP`；单市场榜使用指定市场的成交。资金与 OI 窗口为 `5m`，其余榜单使用 `1h` 的信号计算窗口。资金榜按精确净额降序，缺值只计目标分母而不参与排名。单市场各自缓存 60 秒，`as_of` 可引用当前缓存水位，分页游标绑定同一榜单、范围和页大小。

行情源健康的 `stream_at` 为最近流批次接收时间；`quote_at` 为当前连接中最近被应用的报价事件时间。重复、非目录、未来报价都不会延长新鲜度。`/health.market` 的 `online` 需要两市场各有 30 秒内的新鲜应用报价，不等于连接已打开。质量事件的 `ended_at` 和 `end_state` 区分实际恢复与故障原因变化；`ended_at=null` 表示尚未确认恢复。

异动后续摘要从触发的 `available_at` 向上取整到分钟，取后续 5 个完整分钟。价格与成交覆盖独立，`as_of` 为窗尾加一分钟，晚到数据不计入。OI 与费率以窗口末端之前三分钟内的同合约样本为限。盘口是 `as_of` 后最多 15 秒内结算时读取的已采快照，独立携带观测和可用时间；不是窗口末端盘口，也不从重启后的当前盘口回填。`sealed` 不等于覆盖完整，未存样本不回补。

异动站内提醒与触发证据同事务保存。同一个资产方向聚合最多各有一条 P2 和 P1。通常先发 P2，达到阈值两倍时记 P1。若首次确认已达 P1，只记录 P1。持续触发下的升级要求方向一致且样本连续，原聚合还须已产生 P2。`condition_state` 在聚合内所有触发均有恢复记录后变为 `recovered`，与人工确认各自独立。升级保留更强的观测值，`trigger_event_id` 仍指向对应原子触发。迁移不会为旧触发回填提醒。历史补采不触发提醒。

`/strategy-templates` 另列验收示例 `T05-06`。`quote_volume.rolling` 和 `I02.range_rolling` 使用小时线而不改变旧指标自然周期；`I17.large_positive_buckets` 返回最近三个不重叠 5m 桶中净额为正的桶数，缺任一桶或阈值返回未知；`I10.volume_q95_met` 返回 0/1，解释字段 `observation.reference` 保存实际金额、Q95 门槛及样本数。该指标与使用并列中位法的 `I10.volume_rank` 不同。

`/quotes` 的 `sort` 支持 `id`，以及 `last`、`change_24h`、`quote_volume` 加 `_asc` 或 `_desc`。价格指标使用十进制精确比较，并列按 ID 升序，陈旧、缺报价或缺排序值的目录项置后。快照固定 `snapshot_id`、`as_of`、源状态及报价，游标须沿用原排序、筛选和页大小。快照有效期 30 秒，最多保留 8 份，每份最多 4096 项，同时最多构建 2 份。过期、被淘汰或查询条件变化返回 409，客户端从第一页重取。省略 `sort` 继续使用原数值游标，各页单独读取实时数据。缺报价的交易对仍计入本页目录分母。重复 ID 去重，未知 ID 和跨市场 ID 不计入分母。

`/alerts` 列出已投递到站内的策略提醒。`condition_state` 来自信号的恢复记录。`resolved_at` 表示人工处理完成。`mute` 抑制该信号待发站内升级和外部送达，已进行的投递保留原状态，失败后的重试亦受静默约束。解除静默后被抑制的投递不会补发。策略范围的静默继续使用 `/strategies/{id}/mute/{minutes}`。

策略定义可选 `escalation` 条件节点，随版本、哈希、导入导出及回滚保存，与 root、final 共用指标和复杂度校验。预览行返回该节点的三值证据。初次确认 root 与 final（如配置）均为 TRUE，且 escalation 为 TRUE 时，直接判为 P1，否则为 P2。已触发信号在连续已知窗口满足主条件、确认窗口数和升级条件后，可由 P2 升为 P1 一次。未知、断档与恢复后的新信号遵循原确认及冷却规则。升级绕过本信号冷却，遵守策略、告警和渠道静默。P1 排队时抑制同一信号尚未送出的 P2。S026 新模板采用绝对 5m 涨跌幅 ≥10% 作为升级条件，S031 采用 5m 跌幅 ≥6%。历史策略版本省略该条件时维持 P2。`GET /alerts/{id}/actions` 的 `escalate` 记录升级后的提醒修订号和送达时间。

信号列表及详情新增 `severity`、`severity_delivery`（当前严重度的站内送达状态）和可选 `escalation`（升级窗口 cutoff_at、evaluated_at、冻结 evidence）。历史查询按 as_of 隔离升级证据；旧 delivery 继续反映是否已有站内提醒。站内告警新增 `severity` 和 `upgraded_at`（该提醒从 P2 升到 P1 的送达时间，首次即 P1 时为空）。原提醒 ID、人工确认/处理状态和信号追踪保留，送达升级时 revision 加一。外部送达列表每渠道、每严重度独立记录 severity、状态与尝试次数，Webhook 消息新增 severity。观察模式记录严重度证据。迁移 053 将旧提醒与待发记录标记为 P2。

事件详情的 `revision_id` 与 `direction_review` 按 `as_of` 返回。方向可为 `positive`、`negative`、`neutral` 或 `unknown`；`note` 不能为空且最多 480 UTF-8 字节。核验不发送通知、不触发补采。`confirmed_negative_news` 在 24h 跟踪源覆盖完整且相关方向明确时，按事件去重统计人工确认负面且重要度 ≥70 的条目，附事件编号。任何源覆盖不足、相关报道仍待核验或达到扫描上限时均返回 `UNKNOWN`。雷达的 `news_impact_state` 说明是否能使用新闻因子。

信号的 `recovered_at` 是规则首次确认失效的判定时间，新增 `recovered_cutoff_at` 和 `recovery_evidence`，旧记录不补造这两项。追踪的 `path_version=1` 提供 I45 路径：`mfe_bar_open_at`、`mae_bar_open_at` 指极值首次出现的分钟桶；`reversal_at` 指首次收盘穿越锚点的闭合边界，`reversal_direction` 为 `above` / `below`。只有 `status=covered` 且 `path_version=1` 时，无反转时点才表示完整窗口未检出；待结算或旧结果为 `path_version=0`。

`archive_compaction` 返回最近任一归档层成功切换的源/目标周期、时间范围、删除行数、节省字节及待清理标志；保留 `minute_compaction` 作为最近一条 1m → 5m 专用摘要。各自没有记录时为 `null`。

`GET /system/archive-preview` 只读，返回当前时间、写入余量限制及各档普通/重点保留天数。每档最多检查一个到期分片：无到期样本为 `null`；原分片缺失或校验失败标为 `unreadable`。通过检查时返回拟降采样行、保留原因及新增粗桶数；分片大小不是预计净节省。若后台正在切换归档、另一预览正在执行或检查超时，返回 503，不排队等待。

`GET /news-events/{id}?as_of=<UTC 毫秒>` 读取单条新闻聚合在该时点已采集的版本；若尚未可见则返回 404。`GET /news-events/{id}/anomalies` 接受同样的 `as_of`，只关联已发布且已采集、在发布时间起 24 小时内触发的已记录异动，对每次异动使用其开始时已知的新闻修订。返回 `related`、`no_recorded_match` 或 `published_time_unknown`，以及扫描/展示截断标志。匹配依据为标的或宏观主题，不表示价格因果。记录中的 `instrument_id`、`observed_at`、`as_of` 可用于只读 `/bars` 和 `/features` 历史切片。

`GET /news-alerts` 含 `rule`（`S022` 或 `news.important`）及 `monitor_count`（本事件曾创建的申请数，不是实时订阅数）。`GET /monitor-pool` 的 `sources` 可含 `news`，表示当前有效的新闻 L3 申请。请求期限两小时，每条最多三个标的、同时最多八个标的；人工锁定优先，同标的已有新闻申请不重复续期，实际分配仍受监控池容量约束。

`PUT /watch-batch` 接收 `watched` 和 `items`（1–50 个含 `asset_id`、`revision` 的对象）。数据库以资产为单位、跨现货及永续共享自选。修订冲突返回 409，任一条不存在返回 404；整批均不落库。重复标的、缺字段或超量返回 400。成功返回每个资产确认后的状态及修订号；重复设置同一状态不会增加修订。

`GET /strategies/{id}/export` 下载已保存的当前版本，格式为 `talon.strategy`（`schema: 1`）。`POST /strategies/import` 接受最多 64 KiB 的该格式并返回保存的草稿（HTTP 201）。静态范围使用平台、市场类别、交易对符号和资产键，不使用源数据库的整数 ID；目的地缺少任何映射时整份拒绝。未知字段、运行状态、凭据引用和投递配置不属于格式。导入不激活规则，也不覆盖同名草稿。

`GET /news-heat/ranking` 不接收查询参数，按当前自选计算 I38，返回 `as_of`、`watched`、`ranked`、`status` 和 `data`。每行包括资产 ID、代号、当前窗口、有效历史样本数及分位；分位为空时不参与排名。自选超过 50 项返回 `watch_limit` 和空列表。与单资产查询共享并发槽；繁忙或超时返回 503。这是只读计算，不触发采集或通知。

`GET /sector-tags/{asset_id}` 返回资产当前 `tags` 和 `revision`；`PUT` 提交同形对象整体替换，空数组清除，修订冲突返回 409。每资产最多 8 个、全局最多 32 个活动标签。标签默认手工，不从 ticker 推断板块，不接受回填生效时点。`GET /market-breadth` 的 `latest.sectors` 给出当前扫描板块统计，独立判断板块覆盖；`sector_reports` 给出最近最多 30 条冻结记录。`median_return`、`btc_spread`、`volume_change` 缺证据时为 `null`。外部来源不可用时只把历史报告当历史。

`POST /news-events/{id}/corroboration` 提交当前 `revision_id`、`compared_revision_id`、`review_id`（初次为空字符串）、`verdict`（`independent`、`syndicated`、`conflict`、`unknown`）与 `note`。版本失效或其他编辑先保存时返回 409；不满足独立条件返回 422。新闻列表和详情返回每篇 `revision_id` 及当前事件的 `corroboration`（没有核验为 `null`），包含 `bonus`、`superseded`、对照版本和核验时间。历史查询仅取当时可见结论，查询和保存都不会启动外部采集。

`GET /system` 的 `research` 提供 `paused`、`revision` 与 `updated_at`。`PUT /system/research` 发送 `paused` 和当前 `revision`，成功返回新状态，修订过期返回 409。该状态控制附加异动采样、雷达扩展小时基线和手动期限补算，核心行情、通知、策略运行及归档保留继续运行。这个设置与数据目录一起备份和恢复。

`GET /anomaly-episodes/{id}/news` 的每个窗口最多显示 12 个有明确发布时间的去重事件；`matches` 是本次扫描内的匹配总数。`unplaced` 列出当时已采集但无法确定发布时间的相关报道，不计作定时窗命中。无定时窗匹配但有此类报道时，状态为 `publication_unknown`；达到扫描上限返回 `truncated`，不能据此认定无新闻。

`GET /strategy-signals/{id}/tracks` 的 `return_issue`、`path_issue`、`benchmark_issue` 分开描述不可用原因，例如 `anchor_missing`、`endpoint_missing`、`minutes_missing`、`archive_unavailable` 或 `market_missing`。空值不表示零收益；旧行未记录原因时省略。`retry_at` 表示结算失败后的下次重试时间。`measured_at` 记录结算读取的数据水位（到期加一分钟），`settled_at` 记录新结算结果写入前的时间。复盘时点查询对旧结算沿用 `measured_at`，对新结果同时检查两者。

期限内目录明确观测到下架、到期时仍为下架且终点缺价时，追踪和补算结果返回 `delisted_at`。这个字段是目录观测时刻，`/strategy-review` 将此类样本计入 `missing` 并同时列出 `delisted` 子计数。目录暂缺、后来才得知的下架、恢复交易后的缺价，以及归档不可读分别保留原质量原因。

策略定义可选 `sample_group`，随不可变版本存储。未设置的版本归为 `unclassified`。更新定义省略该字段时继承当前版本，显式传 `unclassified` 可清除分类。`/strategy-review` 的人工标记使用查询水位前最后一次保存的版本；升级前只保留旧库中已有的那条标记。

`POST /strategies/{id}/versions` 的 `base_revision` 是当前可变策略修订，不是策略定义版本。定义通过校验后总是创建下一个不可变版本和新草稿。指定版本的预览使用该版本保存的条件树，不受当前策略指针切换影响。启用操作同时比较 `version` 与 `revision`，仅切换到显式指定的当前版本；`mode=observation` 不产生正式提醒，`mode=strict` 必须附 `confirmed: true`。状态变更不追溯评估旧 K 线。

追踪补算使用已有信号、原触发锚点及本地可见行情。请求数据水位须介于到期加一分钟和当前时刻之间。结算可见水位之后采到的修订会影响显式补算，原信号、实时结算、追踪队列和外部告警继续保留。每次只算一个期限，全局同时运行一项，暂停可选研究后只允许读取。补算复盘以查询时点前每个信号和期限最新保存的一次补算为分母，结果不会进入默认实时复盘。完整历史策略回放由独立研究流程跟踪。
| GET `/monitor-pool` | 当前无参数 | 各资产申请等级、容量分配、人工锁定及两市场采样目标数 |
| GET `/monitor-pool/{asset_id}` | 资产 ID | 资产池等级、申请来源、两市场采样选择状态及永续最新样本质量 |
| PUT `/monitor-pool/{asset_id}/{level}` | `2`–`4` 固定等级，`1` 取消人工固定 | 返回人工等级，其他来源的采集申请继续有效 |
| PUT `/watch/{asset_id}` | `watched`、当前 `revision` | 更新跨市场共享自选状态，返回确认后的 watched 状态和修订号；修订冲突返回 409 |
| GET `/episodes` | `as_of`、`window`、`scope`、`asset_id`、`kind`、`limit`、`cursor` | 异动、策略信号、新闻和日历统一时间线；游标绑定时点与全部筛选 |
| GET `/strategy-signals/{id}`、`/strategy-signals/{id}/tracks` | 信号标识 | 冻结证据、恢复状态、到期任务与结果 |
| POST `/jobs`、GET `/jobs/{id}` | allowlisted kind、范围、预算 | 202 + job_id，进度、失败、取消原因 |
| PUT `/channels/{id}` | `enabled`、当前 `revision`；密钥仍通过启动配置维护 | 本地启停外部渠道；未配置启用返回 422，修订冲突返回 409，已抑制投递不因重新启用补发 |

默认 limit 50，最大 500；`from` 含、`to` 不含；分页使用稳定排序键与 ID，游标绑定筛选与快照。新建返回 201，异步任务 202。写操作校验同源会话、修订号及 `Idempotency-Key`，同键同体返回原结果，不同体 409。错误包含 `code/message/field?/retry_after_ms?/request_id`：400 格式、401/403 身份、404 不存在、409 冲突、422 语义、429 限流、503 未就绪。成功但数据不全使用 200 + quality，不把未知编码成 0。

工作台先用 `GET /api/v1/session` 和 `X-Talon-Session: 1` 初始化会话。响应设置进程生命周期内有效的 `HttpOnly`、`SameSite=Strict` Cookie，并返回 `csrf_token`，响应禁止缓存。WebSocket 握手携带该 Cookie。API 写请求同时发送 Cookie 和 `X-Talon-CSRF`。缺少有效会话返回 401，防跨站令牌错误或请求来源不符返回 403，响应包含 JSON 错误和请求 ID。服务重启后，客户端重新初始化会话。健康检查及 REST 读接口可直接调用。

`/features` 为均线、MACD、RSI 等递推指标最多预读 500 根查询起点前的闭合桶。断档重置连续指标，数据不足时返回 `null`。每根结果按该桶前 30 天的同周期成交额计算精确十进制中位分位，基线至少覆盖 90% 且不少于 100 个桶。晚于 `as_of` 的修订不进入计算。`ids` 为逗号分隔的指标组（`I01` 至 `I10`），省略时返回完整字段；不请求 I10 时省去该项的长期分位扫描。

`/monitor-pool/{asset_id}` 按市场返回 `selected`、`collector_capacity`、`pool_capacity`、`level1` 或 `no_trading_instrument`。`selected` 表示在基础采样预算中被选中，策略追踪可单独占用实时 K 线采样位。`open_interest_quality` 与 `funding_quality` 根据各自的观测时间与查询水位返回 `OK`、`STALE` 或 `WARMUP`。市场访问和目录状态见 `/sources`。

新闻筛选先选出 `as_of` 可见的各稿件最新修订。资产和发布时间范围条件须在同一篇可见稿件上命中。当请求时间范围时发布时间未知的稿件不计入，单独请求资产时仍可返回带明确资产证据的未定时稿件。筛选最多检查 300 个事件，每个事件最多查看 100 篇稿件。

`/jobs` 的补采任务每页最多 500 桶，读取本地目录与缓存，仅写入缺失的闭合桶。最多 20 项有效任务，单后台执行，重启从持久游标恢复。空间受保护时等待，临时来源失败按 `Retry-After` 退避，限额在异步队列中按市场共享。禁止访问的来源以错误码结束。完成扫描但仍有缺口的任务为 `partial`。取消后的请求不能再写入，之前已提交的历史保留。补采保持静默，不触发历史告警。离线实例可读旧任务和取消，暂不接收新任务。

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

行情 `source.stream_at` 是最近收到有效格式的实时批次时间，`source.quote_at` 是当前连接最近接受的目录内报价的交易所观测时间。行情订阅的 `quote_fresh` 由服务器判定：连接在线，观测时间不晚于评估时刻且不早于 30 秒前。不因 REST 快照或重复报价而刷新；从新鲜变为过期时，即使没有行变化也发送增量。只读 `GET /quote-quality-incidents` 返回未关闭优先的近期事件。`component` 为 `catalog`、`stream`、`trades` 或 `depth`；`symbol` 仅用于单标的事件。`end_state` 为 `changed`、`recovered` 或 `unsubscribed`，未结束时为空且 `ended_at: null`。

## 内部事件信封

`event_id, schema, kind, venue_id, instrument_id?, source_id, source_seq?, event_at, received_at, available_at, trace_id, parent_id?, mode, quality, payload`。新闻另有 `published_at?`；不可靠时不改原值。事件类型分 `market.trade/market.bar_closed/book.gap/feature.ready/news.revised/anomaly.detected/signal.created/alert.enqueued/track.matured`。来源 ID 和本地事件 ID 分离，去重键由具体流规定。版本不兼容进入隔离和质量告警，不将错误流转成正常空数据。
