CREATE TABLE research_control (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    paused INTEGER NOT NULL CHECK(paused IN (0,1)),
    revision INTEGER NOT NULL CHECK(revision>=0),
    updated_at INTEGER NOT NULL CHECK(updated_at>=0)
) STRICT;

INSERT INTO research_control VALUES(1,0,0,0);
