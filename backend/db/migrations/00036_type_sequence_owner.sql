-- +goose Up
-- A record type's numbering sequence is made by the database's owner, whoever adds the type (security review M6):
-- with the server on a non-superuser owner role (db.Harden), an app installed by a command-line tool connected as
-- the superuser would otherwise leave a sequence the server cannot use, and its records could not be filed.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION task_types_create_sequence() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    EXECUTE format('CREATE SEQUENCE IF NOT EXISTS %I', 'task_number_' || NEW.type);
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION task_types_create_sequence() FROM PUBLIC;

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION task_types_create_sequence() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    EXECUTE format('CREATE SEQUENCE IF NOT EXISTS %I', 'task_number_' || NEW.type);
    RETURN NEW;
END
$$;
-- +goose StatementEnd
