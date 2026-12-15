# SQLite 表结构与数据字典

[[02_业务数据模型与ER图]] · [[01_数据分层与生命周期]]。逻辑设计供编写迁移，不是已执行的 SQL。版本表顺序迁移，记录脚本哈希、执行时间、应用版本。各连接显式打开外键；核心表用 `STRICT` 或等效校验。

## 统一物理约定

除复合键表外均有 `id INTEGER PRIMARY KEY`。`*_id` 外键、`*_at` UTC 毫秒、计数、布尔 0/1、版本号、间隔秒均 INTEGER；`*_json` 为受版本约束的 TEXT；字符串、枚举、稳定外部 ID 和哈希为 TEXT。金融值以规范十进制 TEXT 交换、由 Go 定点比较；暂存行情用 `*_i` INTEGER+精度版本，超 int64 拒绝并转受控十进制路径。不可对 TEXT 金额作字典序比较。非关键统计分数可用 REAL。`?` 可空，其余默认必填；U 为唯一索引，K 为复合主键，I 为查询索引。可变配置有 `revision,updated_at`。

## 目录与监控

| 表 | 主要列 | 键及限制 |
|---|---|---|
| venue | code, enabled, capability_json | U(code) |
| asset | asset_key, ticker, name, state | U(asset_key)，ticker 不唯一 |
| asset_alias | asset_id, network?, contract?, alias, source, valid_from_at, valid_to_at? | I(alias,valid_from_at) |
| instrument | venue_id, asset_id, kind, symbol, quote, status, listed_at?, delisted_at? | U(venue_id,kind,symbol)，复用代码需有效期映射 |
| instrument_rule | instrument_id, version, tick, step, multiplier, price_scale, qty_scale, effective_at, raw_hash | U(instrument_id,version) |
| watch | asset_id, monitor_status, pool?, pinned, expires_at?, reason | U(asset_id)，运行时 pool 1–4；忽略冲突须先解除锁定 |
| watch_group / group_asset | name, filter_json? / group_id, asset_id | U(name) / K(group_id,asset_id) |
| sector_member | asset_id, sector_code, valid_from_at, valid_to_at?, source | K(asset_id,sector_code,valid_from_at) |
| sector_assignment | asset_id, revision, updated_at | K(asset_id)，标签整体替换的乐观锁 |
| sector_breadth_report | window_at, sector_code, direction, sample | K(window_at,sector_code,direction)，冻结观测值；最近扫描在 `market_breadth_latest.sample.sectors` |
| news_corroboration_review | id, article_id, compared_article_id, verdict, note, reviewed_at | K(id)，两篇文章版本及核验时间；追加，不覆盖旧结论 |
| research_control | singleton, paused, revision, updated_at | 单行，随库备份；只控制可选研究，不控制策略或来源 |
| strategy_track_retry | signal_id, horizon_ms, attempts, retry_at | K(signal_id,horizon_ms)，仅未完成且退避的任务有行；结果提交时原子清除 |
| state_change | entity_type, entity_key, dimension, old_value?, new_value, reason, changed_at | I(entity_key,changed_at) |
| stream_state | instrument_id, stream, epoch, cursor?, watermark_at?, received_at?, quality | K(instrument_id,stream) |
| gap | instrument_id, stream, start_at, end_at?, reason, status | I(status,start_at)，区间左闭右开 |
| bar_stage | instrument_id, interval_s, open_at, rule_version, o_i,h_i,l_i,c_i,volume_i,amount, quality, revision, available_at | K(instrument_id,interval_s,open_at)，高≥开收、低≤开收 |

## 情报及事件

| 表 | 主要列 | 键及限制 |
|---|---|---|
| source | code, category, url, credential_ref?, enabled, interval_s, health, last_ok_at?, etag? | U(code)，禁止明文凭据 |
| source_coverage | source_id, start_at, end_at, status, reason? | I(source_id,start_at)，记录正常无命中与失败的差别 |
| article | source_id, external_key, revision, title, canonical_url, language, digest, summary?, published_at?, collected_at | U(source_id,external_key,revision)，I(collected_at) |
| news_event | event_key, category, scope, first_seen_at, current_version | U(event_key) |
| news_revision | news_event_id, version, status, direction, importance, credibility, occurred_at?, available_at, evidence_json | U(news_event_id,version)，分值 0–100 |
| event_article | news_event_id, article_id, role, linked_at | K(news_event_id,article_id) |
| event_asset | news_event_id, asset_id, confidence, reason, linked_at | K(news_event_id,asset_id) |
| calendar_item | news_event_id?, source_id, external_key, revision, scheduled_at?, source_tz, prior?, consensus?, actual?, unit, available_at | U(source_id,external_key,revision)，I(scheduled_at) |
| atom | dedup_key, instrument_id?, kind, observed_at, available_at, rule_hash, facts_json | U(dedup_key)，I(instrument_id,observed_at) |
| episode / episode_member | scope_key, kind, start_at, end_at?, severity / episode_id, atom_id | I(scope_key,start_at) / K(episode_id,atom_id) |

## 策略及发送

| 表 | 主要列 | 键及限制 |
|---|---|---|
| strategy | name, active_version_id?, status, archived_at? | 生效指针必须属于本策略 |
| strategy_version | strategy_id, version, schema_no, definition_json, digest, created_at, reason | U(strategy_id,version)，发布内容不可变 |
| rule_state | version_id, member_key, last_cutoff_at, streak, episode_key?, cooldown_until_at?, status | K(version_id,member_key) |
| signal | version_id, member_key, cutoff_at, available_at, mode, quality, price?, reason | U(version_id,member_key,cutoff_at,mode)，I(available_at) |
| signal_evidence | signal_id, node_path, observed_at?, available_at?, result, value_json, formula_version | K(signal_id,node_path)，只留必要快照 |
| track | signal_id, member_key, horizon_s, due_at, status, return_ratio?, excess?, mfe?, mae?, quality, result_json? | U(signal_id,member_key,horizon_s)，I(status,due_at) |
| alert_rule | name, version, match_json, recovery_json, actions_json, enabled | U(name,version) |
| alert | signal_id?, episode_id?, rule_id, severity, created_at, condition_state, ack_state, muted_until_at?, note? | 至少一个来源；I(ack_state,created_at) |
| channel | kind, name, secret_ref?, enabled, config_json | U(name)，config 只存非秘密 |
| outbox | alert_id, channel_id, dedup_key, status, attempts, next_at, expires_at, last_error? | U(dedup_key)，I(status,next_at) |

## 运行与研究

| 表 | 主要列 | 键及限制 |
|---|---|---|
| partition | dataset, venue_id?, kind, interval_s, start_at, end_at, relative_path, sha256, schema_no, rows_count, bytes, status, pinned | U(relative_path)，I(dataset,interval_s,start_at) |
| job | dedup_key, kind, payload_json, due_at, lease_until_at?, attempts, status, last_error? | U(dedup_key)，I(status,due_at) |
| setting | key, value_json, revision | U(key)，不存秘密 |
| audit | actor, action, entity_key, before_hash?, after_hash?, occurred_at, reason | I(entity_key,occurred_at) |
| note | asset_id?, title, body_md, snapshot_ref?, review_at?, protected | I(review_at)，个人资料保护 |
| research_run | manifest_hash, strategy_hash, params_json, status, started_at, ended_at?, report_ref? | I(strategy_hash,started_at) |

## 枚举与写入纪律

| 字段 | 值与用途 |
|---|---|
| instrument.kind | `SPOT / USDT_PERP`；状态 `PENDING / TRADING / HALTED / DELISTING / DELISTED / UNKNOWN` |
| quality | `WARMUP / OK / STALE / GAP / INVALID / RECOVERING / UNSUPPORTED`，携带原因，不用数字 0 代替未知 |
| mode / result | `live / observe / backfill`；`TRUE / FALSE / UNKNOWN` |
| status（任务） | `pending / running / done / retry / failed / expired / cancelled` |
| episode | 市场异常 `active / recovered`；操作 `unread / acknowledged / ignored / resolved` 独立存储 |
| 新闻 | `unverified / corroborated / official / corrected / refuted`；方向 `positive / negative / neutral / mixed / uncertain` |

WAL、本地同盘、单写协调；关键事务建议 `synchronous=FULL`，普通聚合先缓冲再小批提交。缓存总目标 32–64 MiB，按连接分配，软预算 128 MiB；短读事务和受限读连接，检查点关注持续读者。索引随查询计划验证，不为每列建立。R0/R1 事务失败必须反馈；SQLite+WAL 接近 1 GiB 先查暂存和索引增长，不在线盲目 VACUUM。
