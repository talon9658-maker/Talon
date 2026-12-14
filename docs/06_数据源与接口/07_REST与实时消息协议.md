# REST、前端 WebSocket 与内部事件协议

[[03_Go与React工程边界]] · [[10_安全与隐私设计]] · [[05_实时事件驱动架构]]。这是建议 v1 契约，后续在代码库生成并校验 OpenAPI 与 WS 样例。路径以 `/api/v1` 为前缀，所有外部 ID 均为字符串，时间 UTC ms，金融金额/比例为无千分位十进制字符串。

## REST 资源

| 方法与路径 | 参数或请求体 | 响应重点 |
|---|---|---|
| GET `/health`、`/resources` | 当前用户会话 | 版本、live/ready、源水位、队列、存储与采样口径 |
| GET `/assets`、`/instruments` | q、kind、status、cursor、limit | 稳定 ID、规则版本、精度、上市期、监控状态 |
| GET `/quotes` | ids 或筛选器、sort、cursor | 行情、来源时间、质量、快照游标与有效市场数 |
| GET `/bars`、`/features` | instrument_id、from、to、interval、指标 IDs | 闭合与预览、覆盖区间、版本、缺口及下一页 |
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
