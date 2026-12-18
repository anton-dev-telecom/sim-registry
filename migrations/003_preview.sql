-- +goose Up
CREATE TABLE previews (
    id text PRIMARY KEY, owner_hash text NOT NULL, created timestamptz NOT NULL DEFAULT now(), payload jsonb NOT NULL
);
CREATE INDEX preview_expiry ON previews (created);
