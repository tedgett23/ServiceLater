-- +goose Up
-- Fields apps add to people (docs/apps-platform.md §8.6): the customers app's company on each person, say. People
-- are core (users); what apps add lives beside them, one row per person with fields as JSON, checked against the
-- installed apps' person_fields definitions in Go. A person reads their own; readers of the directory's details
-- (users:read) read anyone's; users:manage changes them. Changes are in the history as subject person.
CREATE TABLE person_fields (
    user_id    uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    fields     jsonb NOT NULL DEFAULT '{}'::jsonb
        CONSTRAINT person_fields_object CHECK (jsonb_typeof(fields) = 'object' AND pg_column_size(fields) <= 65536),
    updated_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE person_fields ENABLE ROW LEVEL SECURITY;
CREATE POLICY person_fields_select ON person_fields FOR SELECT TO servicelater_app
    USING (user_id = app_current_user_id() OR app_can('users:read'));
CREATE POLICY person_fields_insert ON person_fields FOR INSERT TO servicelater_app WITH CHECK (app_can('users:manage'));
CREATE POLICY person_fields_update ON person_fields FOR UPDATE TO servicelater_app
    USING (app_can('users:manage')) WITH CHECK (app_can('users:manage'));
CREATE POLICY person_fields_delete ON person_fields FOR DELETE TO servicelater_app USING (app_can('users:manage'));

-- +goose StatementBegin
CREATE FUNCTION person_fields_touch() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER person_fields_touch BEFORE UPDATE ON person_fields FOR EACH ROW EXECUTE FUNCTION person_fields_touch();

ALTER TABLE record_history DROP CONSTRAINT record_history_subject_check;
ALTER TABLE record_history ADD CONSTRAINT record_history_subject_check CHECK (subject IN ('task', 'ci', 'setting', 'row', 'person'));
DROP POLICY record_history_select ON record_history;
CREATE POLICY record_history_select ON record_history FOR SELECT TO servicelater_app USING (
    (subject = 'task' AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = subject_id))
    OR (subject = 'ci' AND app_can('cmdb:read'))
    OR (subject = 'setting' AND app_can('settings:manage'))
    OR (subject = 'row' AND EXISTS (SELECT 1 FROM app_rows r WHERE r.id = subject_id))
    OR (subject = 'person' AND (subject_id = app_current_user_id() OR app_can('users:read'))));

-- Each field as it changes (a person's first fields are changes from nothing).
-- +goose StatementBegin
CREATE FUNCTION person_fields_history() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM app_history_fields('person', NEW.user_id, '{}'::jsonb, NEW.fields);
    ELSE
        PERFORM app_history_fields('person', NEW.user_id, OLD.fields, NEW.fields);
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER person_fields_history AFTER INSERT OR UPDATE ON person_fields FOR EACH ROW EXECUTE FUNCTION person_fields_history();

-- +goose Down
DROP TRIGGER person_fields_history ON person_fields;
DROP FUNCTION person_fields_history();
DELETE FROM record_history WHERE subject = 'person';
DROP POLICY record_history_select ON record_history;
CREATE POLICY record_history_select ON record_history FOR SELECT TO servicelater_app USING (
    (subject = 'task' AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = subject_id))
    OR (subject = 'ci' AND app_can('cmdb:read'))
    OR (subject = 'setting' AND app_can('settings:manage'))
    OR (subject = 'row' AND EXISTS (SELECT 1 FROM app_rows r WHERE r.id = subject_id)));
ALTER TABLE record_history DROP CONSTRAINT record_history_subject_check;
ALTER TABLE record_history ADD CONSTRAINT record_history_subject_check CHECK (subject IN ('task', 'ci', 'setting', 'row'));
DROP TABLE person_fields;
DROP FUNCTION person_fields_touch();
