-- Scan roots for `kb sync`: directories walked for ODD feature docs
-- (odd/tasks/*.md). Each root belongs to one already-registered project.
CREATE TABLE IF NOT EXISTS sources (
    path        TEXT PRIMARY KEY,
    project     TEXT NOT NULL,
    created_ts  INTEGER NOT NULL
);
