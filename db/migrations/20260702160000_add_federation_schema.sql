-- +goose Up
CREATE TABLE IF NOT EXISTS federated_server (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    url TEXT NOT NULL,
    username TEXT,
    token TEXT,
    salt TEXT,
    last_sync DATETIME,
    sync_status TEXT,
    error_message TEXT,
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT 1,
    last_sync_cursor INTEGER NOT NULL DEFAULT 0
);

ALTER TABLE media_file ADD COLUMN federated_server_id TEXT REFERENCES federated_server(id) ON DELETE CASCADE;
ALTER TABLE album ADD COLUMN federated_server_id TEXT REFERENCES federated_server(id) ON DELETE CASCADE;
ALTER TABLE artist ADD COLUMN federated_server_id TEXT REFERENCES federated_server(id) ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS idx_media_file_federated_server ON media_file(federated_server_id);
CREATE INDEX IF NOT EXISTS idx_album_federated_server ON album(federated_server_id);
CREATE INDEX IF NOT EXISTS idx_artist_federated_server ON artist(federated_server_id);

-- Add federation_updated_at to media_file, album, and artist
ALTER TABLE media_file ADD COLUMN federation_updated_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE album ADD COLUMN federation_updated_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE artist ADD COLUMN federation_updated_at INTEGER NOT NULL DEFAULT 0;

-- Indexes on federation_updated_at for fast incremental sync querying
CREATE INDEX idx_media_file_federation_updated_at ON media_file(federation_updated_at);
CREATE INDEX idx_album_federation_updated_at ON album(federation_updated_at);
CREATE INDEX idx_artist_federation_updated_at ON artist(federation_updated_at);

-- Create federation_tombstone table for capturing cascade deletions
CREATE TABLE federation_tombstone (
    entity_type TEXT NOT NULL,
    entity_id TEXT NOT NULL,
    deleted_at INTEGER NOT NULL
);
CREATE INDEX idx_federation_tombstone_time ON federation_tombstone(deleted_at);

-- AFTER DELETE triggers to capture tombstones
-- +goose StatementBegin
CREATE TRIGGER media_file_federation_tombstone AFTER DELETE ON media_file
WHEN OLD.federated_server_id IS NULL
BEGIN
    INSERT INTO federation_tombstone (entity_type, entity_id, deleted_at) 
    VALUES ('track', OLD.id, (CAST((julianday('now') - 2440587.5)*86400000 AS INTEGER)));
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER album_federation_tombstone AFTER DELETE ON album
WHEN OLD.federated_server_id IS NULL
BEGIN
    INSERT INTO federation_tombstone (entity_type, entity_id, deleted_at) 
    VALUES ('album', OLD.id, (CAST((julianday('now') - 2440587.5)*86400000 AS INTEGER)));
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER artist_federation_tombstone AFTER DELETE ON artist
WHEN OLD.federated_server_id IS NULL
BEGIN
    INSERT INTO federation_tombstone (entity_type, entity_id, deleted_at) 
    VALUES ('artist', OLD.id, (CAST((julianday('now') - 2440587.5)*86400000 AS INTEGER)));
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER IF EXISTS media_file_federation_tombstone;
DROP TRIGGER IF EXISTS album_federation_tombstone;
DROP TRIGGER IF EXISTS artist_federation_tombstone;
DROP TABLE IF EXISTS federation_tombstone;

DROP INDEX IF EXISTS idx_media_file_federation_updated_at;
DROP INDEX IF EXISTS idx_album_federation_updated_at;
DROP INDEX IF EXISTS idx_artist_federation_updated_at;

ALTER TABLE media_file DROP COLUMN federation_updated_at;
ALTER TABLE album DROP COLUMN federation_updated_at;
ALTER TABLE artist DROP COLUMN federation_updated_at;

DROP INDEX IF EXISTS idx_media_file_federated_server;
DROP INDEX IF EXISTS idx_album_federated_server;
DROP INDEX IF EXISTS idx_artist_federated_server;

ALTER TABLE media_file DROP COLUMN federated_server_id;
ALTER TABLE album DROP COLUMN federated_server_id;
ALTER TABLE artist DROP COLUMN federated_server_id;

DROP TABLE IF EXISTS federated_server;
