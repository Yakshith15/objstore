-- One row per version of an object. The highest version is the current one.
-- Rows are only added or expired, never edited (design D7).
CREATE TABLE IF NOT EXISTS versions (
    bucket       TEXT    NOT NULL CHECK (bucket <> ''),
    key          TEXT    NOT NULL CHECK (key <> ''),
    v_time       INTEGER NOT NULL,
    v_counter    INTEGER NOT NULL,
    v_node       TEXT    NOT NULL,
    deleted      INTEGER NOT NULL CHECK (deleted IN (0, 1)),
    blob_hash    BLOB,
    size         INTEGER NOT NULL CHECK (size >= 0),
    content_type TEXT    NOT NULL,
    created_at   INTEGER NOT NULL, -- Unix milliseconds
    PRIMARY KEY (bucket, key, v_time, v_counter, v_node),
    -- A tombstone has no blob; everything else has a 32-byte SHA-256.
    CHECK ((deleted = 1 AND blob_hash IS NULL) OR
           (deleted = 0 AND blob_hash IS NOT NULL AND length(blob_hash) = 32))
) STRICT, WITHOUT ROWID;

-- Garbage collection asks "does any row mention this blob?"
CREATE INDEX IF NOT EXISTS versions_by_blob ON versions (blob_hash)
    WHERE blob_hash IS NOT NULL;

-- The highest version this node has made or received (design D11).
CREATE TABLE IF NOT EXISTS clock (
    id        INTEGER PRIMARY KEY CHECK (id = 1),
    v_time    INTEGER NOT NULL,
    v_counter INTEGER NOT NULL,
    v_node    TEXT    NOT NULL
) STRICT;

INSERT OR IGNORE INTO clock (id, v_time, v_counter, v_node) VALUES (1, 0, 0, '');

-- Versions that still have to reach a peer (design D10). Not used yet.
CREATE TABLE IF NOT EXISTS outbox (
    peer            TEXT    NOT NULL,
    bucket          TEXT    NOT NULL,
    key             TEXT    NOT NULL,
    v_time          INTEGER NOT NULL,
    v_counter       INTEGER NOT NULL,
    v_node          TEXT    NOT NULL,
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at INTEGER NOT NULL DEFAULT 0, -- Unix milliseconds
    PRIMARY KEY (peer, bucket, key, v_time, v_counter, v_node)
) STRICT, WITHOUT ROWID;
