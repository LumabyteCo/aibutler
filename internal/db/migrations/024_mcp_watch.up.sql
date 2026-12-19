CREATE TABLE IF NOT EXISTS mcp_watch_state (
    server      TEXT PRIMARY KEY,
    repo        TEXT NOT NULL,
    sha         TEXT NOT NULL DEFAULT '',
    version     TEXT NOT NULL DEFAULT '',
    surface     TEXT NOT NULL DEFAULT '',
    checked_at  TEXT NOT NULL,
    changed_at  TEXT
);
