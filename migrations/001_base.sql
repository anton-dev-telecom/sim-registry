-- +goose Up
CREATE TABLE roles (name text PRIMARY KEY, rights text[] NOT NULL);
INSERT INTO roles VALUES
    ('Администратор', ARRAY['*']), ('Наблюдатель', '{}'),
    ('Инженер', ARRAY['create', 'edit', 'icc']),
    ('Руководитель', ARRAY['create', 'edit', 'icc', 'archive', 'import', 'export', 'audit', 'catalog']);
CREATE TABLE departments (name text PRIMARY KEY);
CREATE TABLE operators (name text PRIMARY KEY);
CREATE TABLE tariffs (name text PRIMARY KEY);
CREATE TABLE locations (name text PRIMARY KEY);
CREATE TABLE devices (name text PRIMARY KEY);
INSERT INTO departments VALUES ('');
INSERT INTO operators VALUES ('');
INSERT INTO tariffs VALUES ('');
INSERT INTO locations VALUES ('');
INSERT INTO devices VALUES ('');
CREATE TABLE staff (
    login text PRIMARY KEY, pass text NOT NULL, role text REFERENCES roles NOT NULL,
    dept text NOT NULL DEFAULT '' REFERENCES departments,
    enabled boolean NOT NULL DEFAULT TRUE,
    directory boolean NOT NULL DEFAULT FALSE,
    otp text NOT NULL DEFAULT '', last_otp bigint NOT NULL DEFAULT -1,
    CHECK (dept = '' OR role <> 'Администратор')
);
CREATE TABLE sessions (
    token text PRIMARY KEY, login text REFERENCES staff ON DELETE CASCADE NOT NULL,
    ip text NOT NULL, created timestamptz NOT NULL DEFAULT now(), seen timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_login ON sessions (login);
CREATE TABLE import_sessions (
    id text PRIMARY KEY,
    actor text NOT NULL,
    dept text NOT NULL,
    created timestamptz NOT NULL DEFAULT now(),
    filename text NOT NULL,
    mode text NOT NULL,
    added int NOT NULL,
    changed int NOT NULL,
    skipped int NOT NULL,
    fixed int NOT NULL,
    undone timestamptz
);
CREATE TABLE physical_sims (icc text PRIMARY KEY CHECK (icc <> ''));
CREATE TABLE phone_numbers (
    id bigserial PRIMARY KEY, version bigint NOT NULL DEFAULT 1,
    purpose text NOT NULL, phone text NOT NULL CHECK (phone ~ '^[0-9]{10}$'),
    icc text REFERENCES physical_sims,
    ip text NOT NULL CHECK (ip = '' OR (ip::inet::text = ip || '/32' AND family(ip::inet) = 4)),
    carrier text NOT NULL REFERENCES operators, tariff text NOT NULL REFERENCES tariffs,
    place text NOT NULL REFERENCES locations, paperwork text NOT NULL, note text NOT NULL, peu text NOT NULL,
    status text NOT NULL CHECK (status IN ('Активна', 'Блокировка', 'Резерв', 'Архив')),
    dept text NOT NULL REFERENCES departments, device text NOT NULL REFERENCES devices,
    removed boolean NOT NULL DEFAULT FALSE,
    vals text[] GENERATED ALWAYS AS (
        ARRAY[purpose, phone, coalesce(icc, ''), ip, carrier, tariff, place, paperwork, note, peu, status, dept, device]
    ) STORED
);
CREATE UNIQUE INDEX phone_unique ON phone_numbers (phone) WHERE NOT removed;
CREATE UNIQUE INDEX icc_unique ON phone_numbers (icc) WHERE NOT removed;
CREATE INDEX dept_status ON phone_numbers (dept, status, id) WHERE NOT removed;
CREATE INDEX carrier_idx ON phone_numbers (carrier) WHERE NOT removed;
CREATE INDEX tariff_idx ON phone_numbers (tariff) WHERE NOT removed;
CREATE INDEX ip_idx ON phone_numbers ((nullif(ip, '')::inet)) WHERE NOT removed;
CREATE TABLE sim_assignments (
    id bigserial PRIMARY KEY, number_id bigint NOT NULL REFERENCES phone_numbers,
    dept text NOT NULL,
    phone text NOT NULL,
    icc text NOT NULL REFERENCES physical_sims,
    assigned timestamptz NOT NULL DEFAULT now(),
    released timestamptz,
    actor text NOT NULL
);
CREATE UNIQUE INDEX assignment_current ON sim_assignments (icc) WHERE released IS NULL;
CREATE UNIQUE INDEX number_current ON sim_assignments (number_id) WHERE released IS NULL;
CREATE INDEX assignment_history ON sim_assignments (number_id, id);
CREATE TABLE audit_log (
    id bigserial PRIMARY KEY, at timestamptz NOT NULL DEFAULT clock_timestamp(), actor text NOT NULL, ip text NOT NULL,
    action text NOT NULL,
    detail text NOT NULL,
    dept text NOT NULL DEFAULT '',
    number_id bigint,
    version bigint,
    previous text[],
    current_vals text[],
    batch text
);
CREATE INDEX audit_number ON audit_log (number_id, id);
CREATE INDEX audit_batch ON audit_log (batch) WHERE batch IS NOT NULL;
CREATE INDEX audit_dept ON audit_log (dept, id);
-- +goose StatementBegin
CREATE FUNCTION prevent_changes() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'immutable audit'; END $$;
-- +goose StatementEnd
CREATE TRIGGER immutable_audit
BEFORE UPDATE OR DELETE OR TRUNCATE ON audit_log
FOR EACH STATEMENT
EXECUTE FUNCTION prevent_changes();
-- +goose StatementBegin
CREATE FUNCTION track_number() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE who text:=coalesce(current_setting('app.actor',true),'sql');
BEGIN
 IF TG_OP='UPDATE' AND NEW.version<>OLD.version+1 THEN RAISE EXCEPTION 'invalid revision'; END IF;
 IF TG_OP='INSERT' OR OLD.icc IS DISTINCT FROM NEW.icc OR OLD.phone<>NEW.phone OR OLD.dept<>NEW.dept OR OLD.removed<>NEW.removed THEN
   IF TG_OP='UPDATE' THEN UPDATE sim_assignments SET released=now() WHERE number_id=NEW.id AND released IS NULL; END IF;
   IF NEW.icc IS NOT NULL AND NOT NEW.removed THEN
     INSERT INTO sim_assignments(number_id,phone,icc,actor,dept) VALUES(NEW.id,NEW.phone,NEW.icc,who,NEW.dept);
   END IF;
 END IF;
 INSERT INTO audit_log(actor,ip,action,detail,dept,number_id,version,previous,current_vals,batch)
 VALUES(who,coalesce(current_setting('app.ip',true),''),coalesce(nullif(current_setting('app.action',true),''),TG_OP),
 NEW.phone,NEW.dept,NEW.id,NEW.version,OLD.vals,CASE WHEN NOT NEW.removed THEN NEW.vals END,nullif(current_setting('app.batch',true),''));
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER track AFTER INSERT OR UPDATE ON phone_numbers FOR EACH ROW EXECUTE FUNCTION track_number();
