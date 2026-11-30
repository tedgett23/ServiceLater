-- Run once, when the dev database volume is first created (deploy/dev/compose.yaml). `make dev-test-db` runs it
-- against a volume that already exists. The Go tests truncate servicelater_test, and the migration tests make
-- throwaway databases, so the role needs CREATEDB.
ALTER ROLE servicelater CREATEDB;
SELECT 'CREATE DATABASE servicelater_test OWNER servicelater' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'servicelater_test') \gexec
