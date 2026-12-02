-- +goose Up
-- Apps' tables (docs/apps-platform.md §8.5): reference data an app defines (tables/<name>.yaml), such as the customers
-- app's companies. Every row of every table lives here, named by its table, its fields as JSON (checked by the table's
-- definition in Go, as a CMDB item's are by its class), so an app never changes the schema. A row is named by its
-- display field, unique in its table (case aside). Reading takes data:read:<table>, changing data:write:<table> (or
-- data:<verb>:* for every table). No foreign key to the table's definition: rows outlive an uninstall, as records of
-- a retired type do, and come back with a reinstall.

-- +goose StatementBegin
CREATE FUNCTION app_can_data(p_verb text, p_table text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$ SELECT app_can('data:' || p_verb || ':' || p_table) OR app_can('data:' || p_verb || ':*') $$;
-- +goose StatementEnd

CREATE TABLE app_rows (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    table_name text NOT NULL CHECK (table_name ~ '^[a-z][a-z0-9_]{1,39}$'),
    display    text NOT NULL CHECK (length(btrim(display)) BETWEEN 1 AND 200),
    fields     jsonb NOT NULL DEFAULT '{}'::jsonb
        CONSTRAINT app_rows_fields_object CHECK (jsonb_typeof(fields) = 'object' AND pg_column_size(fields) <= 65536),
    created_by uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX app_rows_display_key ON app_rows (table_name, lower(display));
CREATE INDEX app_rows_display_trgm_idx ON app_rows USING gin (display gin_trgm_ops);
ALTER TABLE app_rows ENABLE ROW LEVEL SECURITY;
CREATE POLICY app_rows_select ON app_rows FOR SELECT TO servicelater_app USING (app_can_data('read', table_name));
CREATE POLICY app_rows_insert ON app_rows FOR INSERT TO servicelater_app WITH CHECK (app_can_data('write', table_name));
CREATE POLICY app_rows_update ON app_rows FOR UPDATE TO servicelater_app USING (app_can_data('write', table_name))
    WITH CHECK (app_can_data('write', table_name));
CREATE POLICY app_rows_delete ON app_rows FOR DELETE TO servicelater_app USING (app_can_data('write', table_name));

-- +goose StatementBegin
CREATE FUNCTION app_rows_touch() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    NEW.updated_at = now();
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER app_rows_touch BEFORE UPDATE ON app_rows FOR EACH ROW EXECUTE FUNCTION app_rows_touch();

-- History of rows (subject row), as of CMDB items: created and deleted with their name, each field as it changes.
ALTER TABLE record_history DROP CONSTRAINT record_history_subject_check;
ALTER TABLE record_history ADD CONSTRAINT record_history_subject_check CHECK (subject IN ('task', 'ci', 'setting', 'row'));
DROP POLICY record_history_select ON record_history;
CREATE POLICY record_history_select ON record_history FOR SELECT TO servicelater_app USING (
    (subject = 'task' AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = subject_id))
    OR (subject = 'ci' AND app_can('cmdb:read'))
    OR (subject = 'setting' AND app_can('settings:manage'))
    OR (subject = 'row' AND EXISTS (SELECT 1 FROM app_rows r WHERE r.id = subject_id)));

-- +goose StatementBegin
CREATE FUNCTION app_rows_history() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM app_history('row', NEW.id, 'created', '', NULL, jsonb_build_object('table', NEW.table_name, 'display', NEW.display));
    ELSIF TG_OP = 'DELETE' THEN
        PERFORM app_history('row', OLD.id, 'deleted', '', jsonb_build_object('table', OLD.table_name, 'display', OLD.display), NULL);
    ELSE
        PERFORM app_history_change('row', NEW.id, 'display', to_jsonb(OLD.display), to_jsonb(NEW.display));
        PERFORM app_history_fields('row', NEW.id, OLD.fields, NEW.fields);
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER app_rows_history AFTER INSERT OR UPDATE OR DELETE ON app_rows FOR EACH ROW EXECUTE FUNCTION app_rows_history();

-- Built-in admins may read and change every table's rows, agents read them.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_seed_builtin_roles() RETURNS void
    LANGUAGE sql
    AS $$
    INSERT INTO roles (name, label, description, permissions) VALUES
        ('admin', 'Admin', 'Everything, including people, groups and roles.',
         '{apps:manage,calendars:manage,catalog:manage,cmdb:manage,cmdb:read,comments:delete,comments:internal,data:read:*,data:write:*,forms:manage,freezes:manage,groups:manage,instance:backup,instance:clone,knowledge:publish,knowledge:read_internal,knowledge:write,query:run,records:create:*,records:delete:*,records:read:*,records:update:*,reports:read,restricted:read,roles:manage,rules:edit,scripts:edit,slas:manage,settings:manage,users:manage,users:read,workflows:edit,workflows:read_all,workflows:run}'),
        ('agent', 'Agent', 'Works tickets of every type: sees, files and edits them, writes internal notes, runs workflows.',
         '{cmdb:read,comments:internal,data:read:*,knowledge:read_internal,knowledge:write,records:create:*,records:read:*,records:update:*,reports:read,users:read,workflows:read_all,workflows:run}'),
        ('end_user', 'End user', 'Files tickets and follows their own.', '{}')
    ON CONFLICT (name) DO UPDATE SET label = EXCLUDED.label, description = EXCLUDED.description,
        permissions = EXCLUDED.permissions, updated_at = now();
$$;
-- +goose StatementEnd
SELECT app_seed_builtin_roles();

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_seed_builtin_roles() RETURNS void
    LANGUAGE sql
    AS $$
    INSERT INTO roles (name, label, description, permissions) VALUES
        ('admin', 'Admin', 'Everything, including people, groups and roles.',
         '{apps:manage,calendars:manage,catalog:manage,cmdb:manage,cmdb:read,comments:delete,comments:internal,forms:manage,freezes:manage,groups:manage,instance:backup,instance:clone,knowledge:publish,knowledge:read_internal,knowledge:write,query:run,records:create:*,records:delete:*,records:read:*,records:update:*,reports:read,restricted:read,roles:manage,rules:edit,scripts:edit,slas:manage,settings:manage,users:manage,users:read,workflows:edit,workflows:read_all,workflows:run}'),
        ('agent', 'Agent', 'Works tickets of every type: sees, files and edits them, writes internal notes, runs workflows.',
         '{cmdb:read,comments:internal,knowledge:read_internal,knowledge:write,records:create:*,records:read:*,records:update:*,reports:read,users:read,workflows:read_all,workflows:run}'),
        ('end_user', 'End user', 'Files tickets and follows their own.', '{}')
    ON CONFLICT (name) DO UPDATE SET label = EXCLUDED.label, description = EXCLUDED.description,
        permissions = EXCLUDED.permissions, updated_at = now();
$$;
-- +goose StatementEnd
SELECT app_seed_builtin_roles();
DROP TRIGGER app_rows_history ON app_rows;
DROP FUNCTION app_rows_history();
DELETE FROM record_history WHERE subject = 'row';
DROP POLICY record_history_select ON record_history;
CREATE POLICY record_history_select ON record_history FOR SELECT TO servicelater_app USING (
    (subject = 'task' AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = subject_id))
    OR (subject = 'ci' AND app_can('cmdb:read'))
    OR (subject = 'setting' AND app_can('settings:manage')));
ALTER TABLE record_history DROP CONSTRAINT record_history_subject_check;
ALTER TABLE record_history ADD CONSTRAINT record_history_subject_check CHECK (subject IN ('task', 'ci', 'setting'));
DROP TABLE app_rows;
DROP FUNCTION app_rows_touch();
DROP FUNCTION app_can_data(text, text);
