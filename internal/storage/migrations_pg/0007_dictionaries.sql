-- +goose Up
-- 0007_dictionaries.sql — dictionary normalization (fixed three dictionaries).
--
-- The "built-in default + file override" model is replaced by a PostgreSQL
-- entry store: the scanner consumes database rows only. dictionary_entry holds
-- the entries of the fixed dictionaries (name is one of the catalog entries in
-- internal/service/rules/dictionary_catalog.go); dictionary_state records
-- whether the operator modified a dictionary after seeding (modified=true)
-- so boot never replays seeds over operator content.

CREATE TABLE dictionary_entry (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name TEXT NOT NULL,
  kind TEXT NOT NULL DEFAULT 'entry',      -- entry | username | password
  value TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (name, kind, value)
);

CREATE INDEX dictionary_entry_name ON dictionary_entry(name);

CREATE TABLE dictionary_state (
  name TEXT PRIMARY KEY,
  modified BOOLEAN NOT NULL DEFAULT FALSE,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
