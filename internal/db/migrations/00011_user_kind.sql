-- +goose Up
ALTER TABLE users ADD COLUMN kind TEXT NOT NULL DEFAULT 'person';

-- +goose Down
ALTER TABLE users DROP COLUMN kind;
