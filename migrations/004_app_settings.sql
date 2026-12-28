-- +goose Up
CREATE TABLE app_settings (
    key text PRIMARY KEY,
    value text NOT NULL
);
INSERT INTO app_settings (key, value)
VALUES (
    'setup_completed',
    CASE WHEN EXISTS (SELECT 1 FROM staff) THEN 'true' ELSE 'false' END
);

-- +goose Down
DROP TABLE app_settings;
