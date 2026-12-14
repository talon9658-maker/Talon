CREATE TABLE anomaly_episode (
    id INTEGER PRIMARY KEY,
    asset_id INTEGER NOT NULL REFERENCES asset(id),
    direction TEXT NOT NULL CHECK(direction IN ('up','down','neutral')),
    start_at INTEGER NOT NULL,
    end_at INTEGER NOT NULL CHECK(end_at > start_at)
) STRICT;

CREATE INDEX anomaly_episode_lookup ON anomaly_episode(asset_id,direction,start_at);

CREATE TABLE anomaly_episode_member (
    event_id INTEGER PRIMARY KEY REFERENCES anomaly_event(id),
    episode_id INTEGER NOT NULL REFERENCES anomaly_episode(id)
) STRICT;

CREATE INDEX anomaly_episode_members ON anomaly_episode_member(episode_id);
