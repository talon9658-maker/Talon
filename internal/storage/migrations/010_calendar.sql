CREATE TABLE calendar_event (
    event_key TEXT NOT NULL,
    source TEXT NOT NULL CHECK(source IN ('manual','fomc')),
    revision INTEGER NOT NULL,
    title TEXT NOT NULL,
    category TEXT NOT NULL,
    url TEXT NOT NULL,
    time_zone TEXT NOT NULL,
    local_date TEXT NOT NULL,
    scheduled_at INTEGER NOT NULL,
    prior TEXT NOT NULL,
    forecast TEXT NOT NULL,
    actual TEXT NOT NULL,
    importance INTEGER NOT NULL CHECK(importance BETWEEN 1 AND 3),
    asset_id INTEGER REFERENCES asset(id),
    cancelled INTEGER NOT NULL CHECK(cancelled IN (0,1)),
    available_at INTEGER NOT NULL,
    PRIMARY KEY(source,event_key,revision)
) STRICT, WITHOUT ROWID;

CREATE TABLE calendar_reminder (
    id INTEGER PRIMARY KEY,
    source TEXT NOT NULL,
    event_key TEXT NOT NULL,
    revision INTEGER NOT NULL,
    offset_minutes INTEGER NOT NULL,
    due_at INTEGER NOT NULL,
    emitted_at INTEGER NOT NULL,
    UNIQUE(source,event_key,revision,offset_minutes),
    FOREIGN KEY(source,event_key,revision) REFERENCES calendar_event(source,event_key,revision)
) STRICT;
