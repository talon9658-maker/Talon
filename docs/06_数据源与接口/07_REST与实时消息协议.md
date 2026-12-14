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
| GET `/anomaly-episodes/{id}/news` | 异动聚合 ID | 触发当时三个回看窗口的新闻证据及覆盖状态 |
| GET `/calendar`、`/calendar-reminders` | 日历可传 `as_of` | 日历修订视图及最近站内提醒 |
| PUT `/calendar/{key}` | 来源地区日期与时间、IANA 时区、`revision`、指标值及重要度 | 以版本校验创建、修订、取消手工事件 |
| GET `/trade-flow` | `instrument_id`、`window`（1h/4h/24h）、`as_of` | 采集覆盖、净额、UTC 日 CVD、价格箱及价值区域 |
| GET `/depth`、`/contract-analysis` | `instrument_id` | 新鲜盘口、覆盖带、基差、OI 数量变化、持仓比和同窗成交背离 |
| GET `/radar` | 当前无参数 | L3+ 排序样本、分数、因子覆盖及 M02/M07 证据 |
| GET `/anomalies/{id}/analysis` | 原子触发 ID | 当时冻结的成交、永续与盘口特征，有缺项时保留空字段 |
| POST `/strategies/preview` | `tree`、可选 `instrument_ids` 和 `as_of` | 只读条件求值，最多 20 个交易对，每个节点返回真、假或未知及指标证据 |
| GET `/strategy-templates`、`/strategies` | 当前无参数 | 首批模板与当前策略版本 |
| POST `/strategies`、PUT `/strategies/{id}` | 名称、条件树、修订号及生命周期动作 | 保存不可变版本，编辑或恢复创建新草稿 |
| GET `/strategies/{id}/versions` | 策略 ID | 历史定义、SHA-256 和创建时间 |
| PUT `/strategies/{id}/mute/{minutes}` | `0` 解除静默，`1`–`1440` 分钟 | 只控制站内发送 |
| GET `/strategy-signals`、`/strategy-signals/{id}/tracks` | 可指定单条信号查看到期任务 | 命中时点、版本、冻结证据、送达及追踪覆盖 |
| PUT `/strategy-alerts/{id}/ack` | 站内提醒 ID | 幂等确认 |
| GET `/notification-channels`、`/strategy-signals/{id}/deliveries` | 可查询指定信号的外部投递 | 配置状态、投递结果及尝试次数 |
| GET `/strategy-review` | 当前无参数 | 按策略版本、模式与期限汇总复盘覆盖、收益及基准 |
| GET/PUT `/strategy-signals/{id}/feedback` | 信号 ID、标记、备注 | 独立保存人工评估 |
| GET `/system`、POST `/system/backups` | 本地操作 | 运行资源、空间保护状态及一致性备份结果 |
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

## 内部事件信封

`event_id, schema, kind, venue_id, instrument_id?, source_id, source_seq?, event_at, received_at, available_at, trace_id, parent_id?, mode, quality, payload`。新闻另有 `published_at?`；不可靠时不改原值。事件类型分 `market.trade/market.bar_closed/book.gap/feature.ready/news.revised/anomaly.detected/signal.created/alert.enqueued/track.matured`。来源 ID 和本地事件 ID 分离，去重键由具体流规定。版本不兼容进入隔离和质量告警，不将错误流转成正常空数据。
