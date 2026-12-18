#!/bin/sh
psql --set=app_password="$APP_PASSWORD" -v ON_ERROR_STOP=1 --username postgres --dbname registry <<'SQL'
CREATE ROLE simapp LOGIN PASSWORD :'app_password' NOSUPERUSER NOCREATEDB NOCREATEROLE;
ALTER DATABASE registry OWNER TO simapp;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
GRANT USAGE,CREATE ON SCHEMA public TO simapp;
CREATE EXTENSION pg_trgm;
SQL
