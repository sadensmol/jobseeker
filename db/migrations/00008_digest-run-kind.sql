-- +goose Up
ALTER TABLE digest_run ADD COLUMN kind TEXT NOT NULL DEFAULT 'daily' CONSTRAINT digest_run_kind_ck CHECK (kind IN ('daily', 'show'));

-- +goose Down
ALTER TABLE digest_run DROP COLUMN kind;
