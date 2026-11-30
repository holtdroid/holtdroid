-- +goose Up
DROP TABLE figma_tokens;

-- +goose Down
CREATE TABLE figma_tokens (
    owner TEXT PRIMARY KEY,
    sealed BLOB NOT NULL,
    handle TEXT NOT NULL,
    hint TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL
);
