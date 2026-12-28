-- +goose Up
UPDATE roles SET rights = array_remove(rights, 'backup');
