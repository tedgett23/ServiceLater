-- +goose Up
-- Saying when a change happened (docs/apps-platform.md §7.8, "Importing history"): an app holding
-- records:backdate:<type> may give the time a record was created or a change was made, as an import from another
-- system does. The save path checks the time and sets it for the length of that one save as app.effective_at; the
-- record's created_at and updated_at, and the history it writes, then carry that time instead of now(). When nothing
-- is set, everything is exactly as before.

-- The time the change being saved happened: the one the save gave, else now.
-- +goose StatementBegin
CREATE FUNCTION app_effective_at() RETURNS timestamptz
    LANGUAGE sql STABLE
    AS $$ SELECT coalesce(nullif(current_setting('app.effective_at', true), '')::timestamptz, now()) $$;
-- +goose StatementEnd

-- As 00007_records, but a given time is the record's created_at (a new record) or updated_at. The save path checks
-- the time first and says what is wrong; this refuses what it should never be handed, in case code forgets.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION tasks_touch_and_notify() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    given timestamptz := nullif(current_setting('app.effective_at', true), '')::timestamptz;
BEGIN
    IF given IS NOT NULL THEN
        IF NOT app_can_record('backdate', NEW.type) THEN
            RAISE EXCEPTION 'saying when a change happened needs the records:backdate:% permission', NEW.type
                USING ERRCODE = '42501';
        END IF;
        IF given > now() + interval '1 minute' THEN
            RAISE EXCEPTION 'a change cannot happen in the future' USING ERRCODE = '23514';
        END IF;
    END IF;
    IF TG_OP = 'UPDATE' THEN
        NEW.updated_at = coalesce(given, now());
    ELSIF given IS NOT NULL THEN
        NEW.created_at = given;
        NEW.updated_at = given;
    END IF;
    PERFORM pg_notify('ticket_changes', json_build_object(
        'op', TG_OP, 'id', NEW.id, 'type', NEW.type, 'number', NEW.number, 'status', NEW.status,
        'requester_id', NEW.requester_id, 'assignee_id', NEW.assignee_id)::text);
    RETURN NEW;
END
$$;
-- +goose StatementEnd

-- As 00007_records: a change to an extension row is a change to the record, at the time the save gives.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION extension_touch_task() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    UPDATE tasks SET updated_at = app_effective_at() WHERE id = NEW.task_id;
    RETURN NEW;
END
$$;
-- +goose StatementEnd

-- History says when a change happened (at) and, separately, when it was written down (recorded_at): the two differ
-- only for a change an app said happened earlier. Rows already written were recorded when they happened.
ALTER TABLE record_history ALTER COLUMN at SET DEFAULT app_effective_at();
ALTER TABLE record_history ADD COLUMN recorded_at timestamptz;
UPDATE record_history SET recorded_at = at;
ALTER TABLE record_history ALTER COLUMN recorded_at SET DEFAULT now();
ALTER TABLE record_history ALTER COLUMN recorded_at SET NOT NULL;

-- +goose Down
ALTER TABLE record_history DROP COLUMN recorded_at;
ALTER TABLE record_history ALTER COLUMN at SET DEFAULT now();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION extension_touch_task() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    UPDATE tasks SET updated_at = now() WHERE id = NEW.task_id;
    RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION tasks_touch_and_notify() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        NEW.updated_at = now();
    END IF;
    PERFORM pg_notify('ticket_changes', json_build_object(
        'op', TG_OP, 'id', NEW.id, 'type', NEW.type, 'number', NEW.number, 'status', NEW.status,
        'requester_id', NEW.requester_id, 'assignee_id', NEW.assignee_id)::text);
    RETURN NEW;
END
$$;
-- +goose StatementEnd

DROP FUNCTION app_effective_at();
