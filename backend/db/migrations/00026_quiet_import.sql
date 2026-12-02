-- +goose Up
-- Quiet imports (docs/apps-platform.md §7.8, "Quiet imports"): an app holding records:backdate files a record as it
-- ended up, in one write, with the history of how it got there at the times it gives; no rules, workflows,
-- notifications or SLA clocks (records.Service.CreateQuiet). Three small pieces, each limited to the record being
-- filed: its updated_at may be its last change's time, the usual history triggers stay quiet for it, and
-- app_import_history writes its history.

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
        -- A quiet import files a record as it ended up: last changed at its last change (app.quiet_updated_at), which
        -- is after it was created and not in the future.
        NEW.updated_at = greatest(given, least(coalesce(nullif(current_setting('app.quiet_updated_at', true), '')::timestamptz, given),
                                              now() + interval '1 minute'));
    END IF;
    PERFORM pg_notify('ticket_changes', json_build_object(
        'op', TG_OP, 'id', NEW.id, 'type', NEW.type, 'number', NEW.number, 'status', NEW.status,
        'requester_id', NEW.requester_id, 'assignee_id', NEW.assignee_id)::text);
    RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_history(p_subject text, p_id uuid, p_action text, p_field text, p_old jsonb, p_new jsonb) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
DECLARE
    kind text;
BEGIN
    -- A record being filed by a quiet import (app.quiet_task) gets its history from app_import_history instead, at the
    -- times it gives: only while it has none, so this can never silence the history of a record that already exists.
    IF p_subject = 'task' AND p_id::text = current_setting('app.quiet_task', true)
       AND NOT EXISTS (SELECT 1 FROM record_history h WHERE h.subject = 'task' AND h.subject_id = p_id) THEN
        RETURN;
    END IF;
    IF p_subject = 'task' THEN
        SELECT t.type INTO kind FROM tasks t WHERE t.id = p_id;
    ELSIF p_subject = 'ci' THEN
        SELECT c.class INTO kind FROM cis c WHERE c.id = p_id;
    END IF;
    IF app_history_on(p_subject, kind, p_field) THEN
        INSERT INTO record_history (subject, subject_id, actor_id, on_behalf_of, action, field, old, new)
        VALUES (p_subject, p_id, app_current_user_id(), app_on_behalf_of(), p_action, p_field, p_old, p_new);
    END IF;
END $$;
-- +goose StatementEnd

-- The history of a record a quiet import just filed, as [{at, action, field, old, new}], in one call. Only for a
-- record with no history yet (one being filed: every existing record has at least its creation), as someone who may
-- say when changes happened to its type (records:backdate), at times from its creation to now.
-- +goose StatementBegin
CREATE FUNCTION app_import_history(p_task uuid, p_entries jsonb) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
DECLARE
    t record;
    e jsonb;
    at timestamptz;
BEGIN
    SELECT x.id, x.type, x.created_at INTO t FROM tasks x WHERE x.id = p_task;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'there is no record %', p_task USING ERRCODE = '22023';
    END IF;
    IF EXISTS (SELECT 1 FROM record_history h WHERE h.subject = 'task' AND h.subject_id = p_task) THEN
        RAISE EXCEPTION 'only a record being filed can be given its history' USING ERRCODE = '42501';
    END IF;
    IF NOT app_can_record('backdate', t.type) THEN
        RAISE EXCEPTION 'importing history needs the records:backdate:% permission', t.type USING ERRCODE = '42501';
    END IF;
    FOR e IN SELECT * FROM jsonb_array_elements(p_entries) LOOP
        at := (e ->> 'at')::timestamptz;
        IF at < t.created_at OR at > now() + interval '1 minute' THEN
            RAISE EXCEPTION 'a change at % is before the record was created or in the future', at USING ERRCODE = '23514';
        END IF;
        IF e ->> 'action' NOT IN ('created', 'changed') THEN
            RAISE EXCEPTION 'an imported change is created or changed' USING ERRCODE = '22023';
        END IF;
        IF app_history_on('task', t.type, coalesce(e ->> 'field', '')) THEN
            INSERT INTO record_history (subject, subject_id, at, actor_id, on_behalf_of, action, field, old, new)
            VALUES ('task', p_task, at, app_current_user_id(), app_on_behalf_of(), e ->> 'action', coalesce(e ->> 'field', ''),
                    e -> 'old', e -> 'new');
        END IF;
    END LOOP;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_import_history(uuid, jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_import_history(uuid, jsonb) TO servicelater_app;

-- +goose Down
DROP FUNCTION app_import_history(uuid, jsonb);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_history(p_subject text, p_id uuid, p_action text, p_field text, p_old jsonb, p_new jsonb) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
DECLARE
    kind text;
BEGIN
    IF p_subject = 'task' THEN
        SELECT t.type INTO kind FROM tasks t WHERE t.id = p_id;
    ELSIF p_subject = 'ci' THEN
        SELECT c.class INTO kind FROM cis c WHERE c.id = p_id;
    END IF;
    IF app_history_on(p_subject, kind, p_field) THEN
        INSERT INTO record_history (subject, subject_id, actor_id, on_behalf_of, action, field, old, new)
        VALUES (p_subject, p_id, app_current_user_id(), app_on_behalf_of(), p_action, p_field, p_old, p_new);
    END IF;
END $$;
-- +goose StatementEnd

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
