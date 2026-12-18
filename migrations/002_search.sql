-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;
-- +goose StatementBegin
CREATE FUNCTION sim_search(text[]) RETURNS text LANGUAGE sql IMMUTABLE STRICT AS $$
 SELECT lower(array_to_string($1,' '))
$$;
-- +goose StatementEnd
CREATE INDEX search_idx ON phone_numbers USING gin (sim_search(vals) gin_trgm_ops) WHERE NOT removed;
