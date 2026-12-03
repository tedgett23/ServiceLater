-- +goose Up
-- Records (docs/apps-platform.md §9). Every record type shares one base table, `tasks` (people and the API say
-- "ticket"), and a type that needs typed columns adds a small extension table (class-table inheritance): incidents,
-- changes, requests. Types are rows in task_types, core or defined by apps, each numbering its records on its own
-- (INC42, CHG7). Statuses are not in the schema: they come from the type's lifecycle (an app definition), and core
-- logic works on state_category, stored on the row so it keeps working if that app is removed.

-- The registry of record types. A type with no extension table is just a `tasks` row.
CREATE TABLE task_types (
    type            text PRIMARY KEY CHECK (type ~ '^[a-z][a-z0-9_]{1,30}$'),
    prefix          text NOT NULL UNIQUE CHECK (prefix ~ '^[A-Z]{2,5}$'),
    label           text NOT NULL,
    plural          text NOT NULL DEFAULT '',
    description     text NOT NULL DEFAULT '',
    -- Whether anyone signed in may file one as themselves, without records:create:<type> (incidents, requests).
    anyone_may_file boolean NOT NULL DEFAULT false,
    -- Ordered from the service catalog (requests): anyone may, for the items open to them. Filing one any other way
    -- needs records:create:<type>; the Go save path says so, as RLS cannot see which item was ordered.
    from_catalog    boolean NOT NULL DEFAULT false,
    -- The app that defines it (record_type definitions, §9.5); NULL for the core types. No foreign key: the app's row
    -- goes on uninstall and the type must not. A type whose app is removed is retired: its records keep their
    -- references and can still be opened, but nothing lists or files them.
    owner_app       text,
    retired_at      timestamptz
);
-- Everyone signed in may read the registry (the prefix is part of a record's reference); only the owner writes it.
ALTER TABLE task_types ENABLE ROW LEVEL SECURITY;
CREATE POLICY task_types_select ON task_types FOR SELECT TO servicelater_app USING (true);

-- Private custom record types (docs/apps-platform.md §9.6): a custom app's record types are seen through the wildcard
-- records:<verb>:* only by people holding a role its admins chose (admin, until they choose), or by everyone whose role
-- covers every type when they say so; explicit records:<verb>:<type> grants always count. app_permissions_of adds a
-- !private:<type> marker for each type the wildcard does not cover for the person, and every check that reads the
-- wildcard (app_can_record, app_user_can_record in 00004_access, app_can_cover and app_narrow_permissions in
-- 00016_sign_in, query.records in 00017_query, and authz.Set.CanRecord in Go) honours it, so the rule is worked out
-- once, per transaction, from the same permissions as before. app_permissions_of is defined in 00004_access, before
-- task_types exists, and replaced here with the markers added.
CREATE TABLE app_record_access (
    -- No foreign key: the choice outlives an uninstall, so a reinstalled app, or a retired type's records, are seen
    -- as an admin said, not reset to admins only.
    app_name   text PRIMARY KEY,
    -- roles: only the roles below see its records through the wildcard; everyone: whoever holds it does.
    visibility text NOT NULL DEFAULT 'roles' CHECK (visibility IN ('roles', 'everyone')),
    roles      text[] NOT NULL DEFAULT '{admin}',
    updated_by uuid REFERENCES users (id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE app_record_access ENABLE ROW LEVEL SECURITY;
-- Everyone signed in may read who sees which app's records (the navigation and pickers explain it); changing it
-- changes who sees records, so it takes roles:manage, as restricting a group does.
CREATE POLICY app_record_access_select ON app_record_access FOR SELECT TO servicelater_app USING (app_current_user_id() IS NOT NULL);
CREATE POLICY app_record_access_insert ON app_record_access FOR INSERT TO servicelater_app WITH CHECK (app_can('roles:manage'));
CREATE POLICY app_record_access_update ON app_record_access FOR UPDATE TO servicelater_app USING (app_can('roles:manage'));
CREATE POLICY app_record_access_delete ON app_record_access FOR DELETE TO servicelater_app USING (app_can('roles:manage'));

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_permissions_of(p_user uuid) RETURNS text[]
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT coalesce(array_agg(DISTINCT perm ORDER BY perm), '{}')
    FROM users u
    JOIN LATERAL (
        SELECT unnest(r.permissions) AS perm FROM roles r WHERE r.name = u.role AND u.app_name IS NULL
        UNION
        SELECT unnest(r.permissions) FROM role_grants g JOIN roles r ON r.name = g.role
        WHERE u.app_name IS NULL
          AND (g.user_id = u.id OR g.group_id IN (SELECT m.group_id FROM group_members m WHERE m.user_id = u.id))
        UNION
        SELECT jsonb_array_elements_text(a.manifest -> 'permissions') FROM apps a
        WHERE a.name = u.app_name AND jsonb_typeof(a.manifest -> 'permissions') = 'array'
        UNION
        -- A custom app's record types are private unless its admins say otherwise (app_record_access): the
        -- wildcard records:<verb>:* covers one only for people holding a role the app's access names. The marker
        -- says it does not cover it for this person; explicit records:<verb>:<type> grants still count.
        SELECT '!private:' || tt.type FROM task_types tt
        LEFT JOIN app_record_access a ON a.app_name = tt.owner_app
        WHERE tt.owner_app IS NOT NULL
          AND coalesce(a.visibility, 'roles') = 'roles'
          AND NOT (coalesce(a.roles, '{admin}') && app_roles_of(u.id))
    ) p ON true
    WHERE u.id = p_user AND u.deactivated_at IS NULL;
$$;
-- +goose StatementEnd

-- Each type numbers its records independently: INC1, INC2 ... and CHG1, CHG2 ... An app's type can be removed and
-- defined again (tests do), so a sequence left behind is reused, not an error.
-- +goose StatementBegin
CREATE FUNCTION task_types_create_sequence() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    EXECUTE format('CREATE SEQUENCE IF NOT EXISTS %I', 'task_number_' || NEW.type);
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER task_types_create_sequence AFTER INSERT ON task_types
    FOR EACH ROW EXECUTE FUNCTION task_types_create_sequence();
REVOKE ALL ON FUNCTION task_types_create_sequence() FROM PUBLIC;

-- The core types (apps.CoreRecordTypes). Apps give them their lifecycles and forms.
INSERT INTO task_types (type, prefix, label, plural, anyone_may_file, from_catalog) VALUES
    ('incident',  'INC',  'Incident', 'Incidents', true,  false),
    ('change',    'CHG',  'Change',   'Changes',   false, false),
    ('request',   'REQ',  'Request',  'Requests',  true,  true),
    ('problem',   'PRB',  'Problem',  'Problems',  false, false),
    ('work_task', 'TASK', 'Task',     'Tasks',     false, false);

-- Nobody may file a record of a retired type, whatever it allowed before.
-- +goose StatementBegin
CREATE FUNCTION app_anyone_may_file(p_type text) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$ SELECT coalesce((SELECT anyone_may_file AND retired_at IS NULL FROM task_types WHERE type = p_type), false) $$;
-- +goose StatementEnd

-- Records. Only the save path (internal/records) writes them.
CREATE TABLE tasks (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    type                text NOT NULL REFERENCES task_types (type),
    -- 0 means "assign one": see tasks_assign_number.
    number              bigint NOT NULL DEFAULT 0,
    title               text NOT NULL,
    description         text NOT NULL DEFAULT '',
    -- A status of the type's lifecycle, and its category, which core logic uses ("open" means open or waiting).
    status              text NOT NULL DEFAULT 'new',
    state_category      text NOT NULL DEFAULT 'open' CHECK (state_category IN ('open', 'waiting', 'done', 'closed')),
    priority            smallint NOT NULL DEFAULT 3 CHECK (priority BETWEEN 1 AND 4),
    requester_id        uuid NOT NULL REFERENCES users (id),
    assignee_id         uuid REFERENCES users (id),
    -- The team it is routed to. A group with records cannot be deleted (no cascade): they would change without
    -- passing through the save path, its rules and its audit.
    assignment_group_id uuid REFERENCES groups (id),
    -- A request's tasks (one level; deleting a parent with tasks is refused).
    parent_id           uuid REFERENCES tasks (id) CHECK (parent_id <> id),
    -- Extra fields, the ones the type's form declares (docs/apps-platform.md §8.1), so an app adds fields without a
    -- table change. Values are text, whole numbers or booleans (dates as YYYY-MM-DD, times as RFC 3339 text);
    -- internal/records checks every value against the form on each save, the database only keeps it a sane object.
    fields              jsonb NOT NULL DEFAULT '{}'::jsonb
                        CONSTRAINT tasks_fields_object CHECK (jsonb_typeof(fields) = 'object' AND pg_column_size(fields) <= 65536),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tasks_type_number_key UNIQUE (type, number),
    -- Lets an extension table prove its row belongs to a record of the right type.
    CONSTRAINT tasks_id_type_key UNIQUE (id, type),
    -- The organization (customer) it belongs to: its requester's when filed; null: the provider's own.
    organization_id     uuid REFERENCES organizations (id)
);
CREATE INDEX tasks_requester_idx ON tasks (requester_id);
CREATE INDEX tasks_assignee_idx ON tasks (assignee_id) WHERE assignee_id IS NOT NULL;
CREATE INDEX tasks_assignment_group_idx ON tasks (assignment_group_id) WHERE assignment_group_id IS NOT NULL;
CREATE INDEX tasks_parent_idx ON tasks (parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX tasks_status_idx ON tasks (status);
CREATE INDEX tasks_state_category_idx ON tasks (state_category);
-- The queue's orders, so a page is read from an index and stops after the page instead of sorting every record
-- (ticketIDQuery in internal/api/ticket_list.go): newest first by type (an app's list), and across types (My work),
-- and by last change for a type. Numbers already have tasks_type_number_key.
CREATE INDEX tasks_type_created_idx ON tasks (type, created_at DESC, id DESC);
CREATE INDEX tasks_created_idx ON tasks (created_at DESC, id DESC);
CREATE INDEX tasks_type_updated_idx ON tasks (type, updated_at DESC, id DESC);
CREATE INDEX tasks_organization_idx ON tasks (organization_id, created_at DESC) WHERE organization_id IS NOT NULL;

-- Sharing a record with groups (docs/apps-platform.md §9.9; the user's call 2026-12-02: generic, groups only, two
-- levels). A share gives the members of one group one record: read (see it, comment publicly, as its requester
-- may) or work (also change it, move it and be assigned it, as someone holding records:update for its type may,
-- for this record only). Nothing else: no internal notes, no other records, no permissions. A customer's managers
-- are a group shared at read, a customer's own IT people a group shared at work. Sharing is done by whoever may
-- update records of the type (not by a work share: it cannot pass itself on).
CREATE TABLE task_shares (
    task_id    uuid NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    group_id   uuid NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    access     text NOT NULL CONSTRAINT task_shares_access CHECK (access IN ('read', 'work')),
    created_by uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, group_id)
);
-- A group's records (the primary key covers one record's groups).
CREATE INDEX task_shares_group_tasks_idx ON task_shares (group_id) INCLUDE (task_id);

-- Someone's share of a record: work, read, or null. SECURITY DEFINER: it is part of the tasks read policy, and reading
-- task_shares under RLS from there would recurse. Costly on purpose, so the planner tries it last.
-- +goose StatementBegin
CREATE FUNCTION app_user_task_share(p_user uuid, p_id uuid) RETURNS text
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public COST 1000
    AS $$
    SELECT max(s.access) FROM task_shares s
      JOIN group_members m ON m.group_id = s.group_id AND m.user_id = p_user
     WHERE s.task_id = p_id
$$;
-- +goose StatementEnd
-- The caller's.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_task_share(p_id uuid) RETURNS text
    LANGUAGE sql STABLE COST 1000
    AS $$ SELECT app_user_task_share(app_current_user_id(), p_id) $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_task_share(uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION app_user_task_share(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_task_share(uuid) TO servicelater_app;
GRANT EXECUTE ON FUNCTION app_user_task_share(uuid, uuid) TO servicelater_app;

ALTER TABLE task_shares ENABLE ROW LEVEL SECURITY;
CREATE POLICY task_shares_select ON task_shares FOR SELECT TO servicelater_app
    USING (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id));
CREATE POLICY task_shares_insert ON task_shares FOR INSERT TO servicelater_app
    WITH CHECK (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id AND app_can_record('update', t.type)));
CREATE POLICY task_shares_update ON task_shares FOR UPDATE TO servicelater_app
    USING (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id AND app_can_record('update', t.type)))
    WITH CHECK (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id AND app_can_record('update', t.type)));
CREATE POLICY task_shares_delete ON task_shares FOR DELETE TO servicelater_app
    USING (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id AND app_can_record('update', t.type)));

-- The queue can find candidate IDs directly by group. Reading task_shares as the app role
-- re-enters the tasks RLS policy once per share. This owner query returns only the acting
-- user's own shares, and the outer ticket query still runs under RLS.

-- +goose StatementBegin
CREATE FUNCTION app_shared_task_ids() RETURNS uuid[]
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT ARRAY(SELECT s.task_id FROM group_members m JOIN task_shares s ON s.group_id = m.group_id
                 WHERE m.user_id = app_current_user_id())
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_shared_task_ids() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_shared_task_ids() TO servicelater_app;

-- A record the caller is saving stays visible to them until the transaction ends, even when the save routes it to a
-- restricted group they are not in (handing a misfiled ticket to HR): without this, Postgres would refuse the save,
-- because the row it returns would no longer pass the read policy. Only the save path (internal/records) marks a
-- record, after reading it under RLS, or for a record it is about to create.
-- +goose StatementBegin
CREATE FUNCTION app_mark_saving(p_task uuid) RETURNS void
    LANGUAGE sql VOLATILE
    AS $$ SELECT set_config('app.saving', coalesce(current_setting('app.saving', true), ',') || p_task::text || ',', true) $$;
-- +goose StatementEnd

-- Who sees a record: its requester, and those who may read its type, unless it is routed to a restricted group they
-- are not in (the assignee and restricted:read holders still see it). This is the read policy, and the same check
-- SECURITY DEFINER code uses to judge a record for the caller; saving says whether a record being saved counts.
-- internal/realtime mirrors it (visibleTo, recordAudience).
-- +goose StatementBegin
CREATE FUNCTION app_sees_task(p_id uuid, p_type text, p_requester uuid, p_assignee uuid, p_group uuid, p_saving boolean)
    RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT (p_saving AND position(',' || p_id::text || ',' IN coalesce(current_setting('app.saving', true), ',')) > 0)
        OR app_record_visible(app_current_user_id(), p_requester, p_assignee, p_group,
                              app_can_record('read', p_type), coalesce(current_setting('app.hidden_groups', true), ','),
                              coalesce(current_setting('app.share_groups', true), ',') <> ',' AND app_task_share(p_id) IS NOT NULL)
$$;
-- +goose StatementEnd

-- The same, for someone other than the caller (who gets a notification, say). Works it out from scratch.
-- Whether someone else sees a record (a notification's recipient), with its id (shares are per record).
-- +goose StatementBegin
CREATE FUNCTION app_user_sees_task(p_user uuid, p_type text, p_requester uuid, p_assignee uuid, p_group uuid, p_id uuid)
    RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    WITH actor AS MATERIALIZED (SELECT app_permissions_of(p_user) AS perms)
    SELECT app_record_visible(p_user, p_requester, p_assignee, p_group,
               app_record_permission(',' || array_to_string(perms, ',') || ',', 'read', p_type),
               app_hidden_groups_of(p_user, perms), p_id IS NOT NULL AND app_user_task_share(p_user, p_id) IS NOT NULL)
    FROM actor
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_user_sees_task(uuid, text, uuid, uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_user_sees_task(uuid, text, uuid, uuid, uuid, uuid) TO servicelater_app;

-- +goose StatementBegin
CREATE FUNCTION app_user_sees_task(p_user uuid, p_type text, p_requester uuid, p_assignee uuid, p_group uuid)
    RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT app_user_sees_task(p_user, p_type, p_requester, p_assignee, p_group, NULL)
$$;
-- +goose StatementEnd

-- Filing needs records:create:<type> (or a type anyone may file), and filing for someone else records:update:<type>
-- too. Changing needs records:update:<type> and sight of the record; deleting records:delete:<type>.
ALTER TABLE tasks ENABLE ROW LEVEL SECURITY;
CREATE POLICY tasks_select ON tasks FOR SELECT TO servicelater_app
    USING (app_sees_task(id, type, requester_id, assignee_id, assignment_group_id, true));
CREATE POLICY tasks_insert ON tasks FOR INSERT TO servicelater_app
    WITH CHECK ((app_can_record('create', type) OR app_anyone_may_file(type))
                AND (requester_id = app_current_user_id() OR app_can_record('update', type)));
CREATE POLICY tasks_update ON tasks FOR UPDATE TO servicelater_app
    USING ((app_can_record('update', type) AND app_sees_task(id, type, requester_id, assignee_id, assignment_group_id, true))
           OR app_task_share(id) = 'work')
    WITH CHECK (app_can_record('update', type) OR app_task_share(id) = 'work');
CREATE POLICY tasks_delete ON tasks FOR DELETE TO servicelater_app
    USING (app_can_record('delete', type) AND app_sees_task(id, type, requester_id, assignee_id, assignment_group_id, false));

-- SECURITY DEFINER so that numbering works for whoever inserts, without granting them the sequences.
-- +goose StatementBegin
CREATE FUNCTION tasks_assign_number() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    -- An unregistered type is left at 0 so the foreign key on type reports it, not a missing sequence.
    IF NEW.number = 0 AND EXISTS (SELECT 1 FROM task_types WHERE type = NEW.type) THEN
        NEW.number := nextval(('task_number_' || NEW.type)::regclass);
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd

-- The time the change being saved happened: the one the save gave (app.effective_at, set by the save path for an app
-- holding records:backdate:<type>, docs/apps-platform.md §7.8 "Importing history"), else now.
-- +goose StatementBegin
CREATE FUNCTION app_effective_at() RETURNS timestamptz
    LANGUAGE sql STABLE
    AS $$ SELECT coalesce(nullif(current_setting('app.effective_at', true), '')::timestamptz, now()) $$;
-- +goose StatementEnd

-- A given time (app.effective_at) is the record's created_at (a new record) or updated_at; the save path checks it first
-- and says what is wrong, and this refuses what it should never be handed. Realtime hints carry ids only, never content (clients refetch through the API, so RLS stays the one authority), plus
-- what routing needs: the type and who requested it and is assigned. Trigger names run in alphabetical order, so the
-- number is assigned before the notification is built.
-- +goose StatementBegin
CREATE FUNCTION tasks_touch_and_notify() RETURNS trigger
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
CREATE TRIGGER tasks_assign_number BEFORE INSERT ON tasks
    FOR EACH ROW EXECUTE FUNCTION tasks_assign_number();
CREATE TRIGGER tasks_touch_and_notify BEFORE INSERT OR UPDATE ON tasks
    FOR EACH ROW EXECUTE FUNCTION tasks_touch_and_notify();

-- The same hint for a record something else changed: an item, article or file linked to it, one of a request's
-- tasks, an incident or change linked to a problem.
-- +goose StatementBegin
CREATE FUNCTION task_notify(p_task uuid) RETURNS void
    LANGUAGE sql SECURITY DEFINER SET search_path = public
    AS $$
    SELECT pg_notify('ticket_changes', json_build_object(
        'op', 'UPDATE', 'id', t.id, 'type', t.type, 'number', t.number, 'status', t.status,
        'requester_id', t.requester_id, 'assignee_id', t.assignee_id)::text)
    FROM tasks t WHERE t.id = p_task;
$$;
-- +goose StatementEnd
-- Only triggers (as the owner) call it: nobody may announce changes to records directly.
REVOKE ALL ON FUNCTION task_notify(uuid) FROM PUBLIC;

-- As a trigger on a table linking things to records (task_id): a link added or removed changes what the record shows.
-- +goose StatementBegin
CREATE FUNCTION task_link_notify() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    PERFORM task_notify(coalesce(NEW.task_id, OLD.task_id));
    RETURN NULL;
END
$$;
-- +goose StatementEnd

-- Whoever has a request open sees its tasks come and go: a task's change is also its parent's.
-- +goose StatementBegin
CREATE FUNCTION tasks_notify_parent() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    PERFORM task_notify(NEW.parent_id);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER tasks_notify_parent AFTER INSERT OR UPDATE ON tasks
    FOR EACH ROW WHEN (NEW.parent_id IS NOT NULL) EXECUTE FUNCTION tasks_notify_parent();

-- Changing an extension row is a change to the record, at the time the save gives: bump updated_at and notify,
-- through the task's own trigger.
-- +goose StatementBegin
CREATE FUNCTION extension_touch_task() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    UPDATE tasks SET updated_at = app_effective_at() WHERE id = NEW.task_id;
    RETURN NEW;
END
$$;
-- +goose StatementEnd

-- Incident columns. The composite foreign key ties each row to a task whose type really is 'incident', so an incident
-- row can never hang off a change; every extension table does the same. An extension row is visible, and can be
-- created, exactly when its task is (tasks RLS applies in the subquery); deleting is by cascade from the task.
CREATE TABLE incidents (
    task_id      uuid PRIMARY KEY,
    type         text NOT NULL DEFAULT 'incident' CHECK (type = 'incident'),
    resolution   text NOT NULL DEFAULT '' CHECK (length(resolution) <= 10000),
    -- The problem behind it (docs/apps-platform.md §9.7), one per incident. The generated column lets the foreign key
    -- prove the other end is a problem; deleting a problem that incidents point at is refused (no ON DELETE action),
    -- so a link never vanishes outside the save path.
    problem_id   uuid,
    problem_type text GENERATED ALWAYS AS (CASE WHEN problem_id IS NULL THEN NULL ELSE 'problem' END) STORED,
    FOREIGN KEY (task_id, type) REFERENCES tasks (id, type) ON DELETE CASCADE,
    CONSTRAINT incidents_problem_fk FOREIGN KEY (problem_id, problem_type) REFERENCES tasks (id, type)
);
CREATE INDEX incidents_problem_idx ON incidents (problem_id) WHERE problem_id IS NOT NULL;
ALTER TABLE incidents ENABLE ROW LEVEL SECURITY;
CREATE POLICY incidents_select ON incidents FOR SELECT TO servicelater_app
    USING (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id));
CREATE POLICY incidents_insert ON incidents FOR INSERT TO servicelater_app
    WITH CHECK (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id));
CREATE POLICY incidents_update ON incidents FOR UPDATE TO servicelater_app
    USING ((app_can_record('update', 'incident') OR app_task_share(task_id) = 'work') AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id))
    WITH CHECK (app_can_record('update', 'incident') OR app_task_share(task_id) = 'work');
CREATE TRIGGER incidents_touch_task AFTER UPDATE ON incidents
    FOR EACH ROW EXECUTE FUNCTION extension_touch_task();

-- Change columns. A change has a kind (standard changes are pre-approved, normal ones go to the change advisory board,
-- emergency ones to a smaller board, fast), an assessed risk and impact, a planned window, and the plans that say how
-- it is done, tested and undone. Empty text means not filled in yet; a guard in the change lifecycle decides when it
-- must be. Allowed values are mirrored in apps.ChangeTypes and apps.Levels.
CREATE TABLE changes (
    task_id             uuid PRIMARY KEY,
    type                text NOT NULL DEFAULT 'change' CHECK (type = 'change'),
    change_type         text NOT NULL DEFAULT 'normal' CHECK (change_type IN ('standard', 'normal', 'emergency')),
    risk                text NOT NULL DEFAULT '' CHECK (risk IN ('', 'low', 'medium', 'high')),
    impact              text NOT NULL DEFAULT '' CHECK (impact IN ('', 'low', 'medium', 'high')),
    planned_start       timestamptz,
    planned_end         timestamptz,
    implementation_plan text NOT NULL DEFAULT '' CHECK (length(implementation_plan) <= 10000),
    backout_plan        text NOT NULL DEFAULT '' CHECK (length(backout_plan) <= 10000),
    test_plan           text NOT NULL DEFAULT '' CHECK (length(test_plan) <= 10000),
    -- The problem it fixes. Several changes may fix one problem (a first attempt, a retry); same shape as incidents'.
    problem_id          uuid,
    problem_type        text GENERATED ALWAYS AS (CASE WHEN problem_id IS NULL THEN NULL ELSE 'problem' END) STORED,
    CONSTRAINT changes_window_check CHECK (planned_end > planned_start),
    FOREIGN KEY (task_id, type) REFERENCES tasks (id, type) ON DELETE CASCADE,
    CONSTRAINT changes_problem_fk FOREIGN KEY (problem_id, problem_type) REFERENCES tasks (id, type)
);
-- The change calendar asks which windows overlap a range.
CREATE INDEX changes_window_idx ON changes (planned_start, planned_end) WHERE planned_start IS NOT NULL;
CREATE INDEX changes_problem_idx ON changes (problem_id) WHERE problem_id IS NOT NULL;
ALTER TABLE changes ENABLE ROW LEVEL SECURITY;
CREATE POLICY changes_select ON changes FOR SELECT TO servicelater_app
    USING (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id));
CREATE POLICY changes_insert ON changes FOR INSERT TO servicelater_app
    WITH CHECK (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id));
CREATE POLICY changes_update ON changes FOR UPDATE TO servicelater_app
    USING ((app_can_record('update', 'change') OR app_task_share(task_id) = 'work') AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id))
    WITH CHECK (app_can_record('update', 'change') OR app_task_share(task_id) = 'work');
CREATE TRIGGER changes_touch_task AFTER UPDATE ON changes
    FOR EACH ROW EXECUTE FUNCTION extension_touch_task();

-- A request's own row: the catalog item it was ordered from (empty when staff filed it by hand). It never changes.
CREATE TABLE requests (
    task_id      uuid PRIMARY KEY,
    type         text NOT NULL DEFAULT 'request' CHECK (type = 'request'),
    catalog_item text NOT NULL DEFAULT '' CHECK (catalog_item = '' OR catalog_item ~ '^[a-z][a-z0-9-]{1,62}$'),
    FOREIGN KEY (task_id, type) REFERENCES tasks (id, type) ON DELETE CASCADE
);
CREATE INDEX requests_item_idx ON requests (catalog_item) WHERE catalog_item <> '';
ALTER TABLE requests ENABLE ROW LEVEL SECURITY;
CREATE POLICY requests_select ON requests FOR SELECT TO servicelater_app
    USING (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id));
CREATE POLICY requests_insert ON requests FOR INSERT TO servicelater_app
    WITH CHECK (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id));

-- Whoever has a problem open sees its incidents and changes come, go and move: linking or unlinking one, or a linked
-- one changing status, is a change to the problem too (ids only, as ever).
-- +goose StatementBegin
CREATE FUNCTION problem_link_notify() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    IF OLD.problem_id IS NOT NULL THEN
        PERFORM task_notify(OLD.problem_id);
    END IF;
    IF NEW.problem_id IS NOT NULL AND NEW.problem_id IS DISTINCT FROM OLD.problem_id THEN
        PERFORM task_notify(NEW.problem_id);
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER incidents_notify_problem AFTER UPDATE OF problem_id ON incidents
    FOR EACH ROW WHEN (OLD.problem_id IS DISTINCT FROM NEW.problem_id) EXECUTE FUNCTION problem_link_notify();
CREATE TRIGGER changes_notify_problem AFTER UPDATE OF problem_id ON changes
    FOR EACH ROW WHEN (OLD.problem_id IS DISTINCT FROM NEW.problem_id) EXECUTE FUNCTION problem_link_notify();

-- +goose StatementBegin
CREATE FUNCTION tasks_notify_problem() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    PERFORM task_notify(i.problem_id) FROM incidents i WHERE i.task_id = NEW.id AND i.problem_id IS NOT NULL;
    PERFORM task_notify(c.problem_id) FROM changes c WHERE c.task_id = NEW.id AND c.problem_id IS NOT NULL;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER tasks_notify_problem AFTER UPDATE OF status ON tasks
    FOR EACH ROW WHEN (NEW.type IN ('incident', 'change') AND OLD.status IS DISTINCT FROM NEW.status) EXECUTE FUNCTION tasks_notify_problem();

-- Comments on a record, visible when the record is; internal notes only to comments:internal. Its author may correct
-- its text (comments_update, below); an app's comments say whom it acted for.
CREATE TABLE task_comments (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id      uuid NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    author_id    uuid NOT NULL REFERENCES users (id),
    on_behalf_of uuid REFERENCES users (id) DEFAULT app_on_behalf_of(),
    body         text NOT NULL CHECK (length(body) BETWEEN 1 AND 10000),
    internal     boolean NOT NULL DEFAULT false, -- work notes
    created_at   timestamptz NOT NULL DEFAULT now(),
    -- Set when its author changed its text (comments_guard).
    edited_at    timestamptz
);
CREATE INDEX task_comments_task_idx ON task_comments (task_id, created_at);
ALTER TABLE task_comments ENABLE ROW LEVEL SECURITY;
CREATE POLICY comments_select ON task_comments FOR SELECT TO servicelater_app
    USING (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id) AND (NOT internal OR app_can('comments:internal')));
CREATE POLICY comments_insert ON task_comments FOR INSERT TO servicelater_app
    WITH CHECK (author_id = app_current_user_id()
                AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id)
                AND (NOT internal OR app_can('comments:internal')));
CREATE POLICY comments_delete ON task_comments FOR DELETE TO servicelater_app USING (app_can('comments:delete'));

-- Ids only, never the body; the record's type and requester for routing, and whether it is internal (those go only
-- to comments:internal). The payload key stays ticket_id: "ticket" is what people call these.
-- +goose StatementBegin
CREATE FUNCTION comments_notify() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    PERFORM pg_notify('comment_changes', (SELECT json_build_object(
        'op', TG_OP, 'id', NEW.id, 'ticket_id', NEW.task_id, 'internal', NEW.internal,
        'requester_id', t.requester_id, 'type', t.type) FROM tasks t WHERE t.id = NEW.task_id)::text);
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER comments_notify AFTER INSERT ON task_comments
    FOR EACH ROW EXECUTE FUNCTION comments_notify();

-- Who a comment mentions. Written with the comment, by its author, in the same save; the save path has already
-- checked that each person may read the comment (the record, and internal notes only to comments:internal). Seen
-- when the comment is.
CREATE TABLE task_comment_mentions (
    comment_id uuid NOT NULL REFERENCES task_comments (id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (comment_id, user_id)
);
CREATE INDEX task_comment_mentions_user_idx ON task_comment_mentions (user_id);
ALTER TABLE task_comment_mentions ENABLE ROW LEVEL SECURITY;
CREATE POLICY comment_mentions_select ON task_comment_mentions FOR SELECT TO servicelater_app
    USING (EXISTS (SELECT 1 FROM task_comments c WHERE c.id = comment_id));
CREATE POLICY comment_mentions_insert ON task_comment_mentions FOR INSERT TO servicelater_app
    WITH CHECK (EXISTS (SELECT 1 FROM task_comments c WHERE c.id = comment_id AND c.author_id = app_current_user_id()));

-- Finding and counting records by their form fields (docs/apps-platform.md §5 and §7.8): a query step's or a
-- schedule's where, a rule's or guard's lookups and a script's count() may name fields.<name>, an extra field the
-- record type's form declares. Install checks the name against the form and the operators against its type
-- (internal/apps/formfilter.go); these functions check the name again and quote it, and compare as the value Go
-- sends says (expr.Filter's kind). RLS is unchanged: both functions run as the caller.
--
-- tasks_fields_path_idx serves equality and in (x.fields @> {name: value}) for every field of every type, so
-- "is this ServiceNow number already here" reads a few index entries, not every incident. Ranges (lt, gt...) on a
-- form field read the records of the type.
CREATE INDEX tasks_fields_path_idx ON tasks USING gin (fields jsonb_path_ops);

-- +goose StatementBegin
-- Text as a number, or null when it is not one ("42" and "-1.5" are; "INC42" is not). A function, so the planner
-- cannot fold a cast of text that is no number into an error before the check that leaves it out.
CREATE FUNCTION app_text_number(p text) RETURNS numeric
    LANGUAGE plpgsql IMMUTABLE SET search_path = public
    AS $$
BEGIN
    IF p ~ '^-?[0-9]{1,30}(\.[0-9]{1,30})?$' THEN
        RETURN p::numeric;
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
-- The condition for one filter on a form field (fields.<name>), against tasks x and the filters in $1: the field's
-- value in x.fields compared with $1 -> p_i -> 'value'. The name is checked here as well as at install, and is only
-- ever quoted into the SQL (%L), never pasted.
--
-- eq, ne and in compare values: text, or a number when the text is one ("42" finds a number field holding 42), as
-- x.fields @> {name: value}, which tasks_fields_path_idx serves. A record without the field is not equal to anything,
-- as a column that is null is. Ranges compare as p_kind says, which Go works out from the value it sends
-- (expr.Filter): number, or time (dates are kept as YYYY-MM-DD, midnight UTC as expressions see them; times as RFC
-- 3339). Comparing times for equality uses the time too, so 2026-01-01T00:00:00Z equals the date 2026-01-01.
CREATE FUNCTION app_form_field_condition(p_field text, p_kind text, p_op text, p_i integer) RETURNS text
    LANGUAGE plpgsql IMMUTABLE SET search_path = public
    AS $$
DECLARE
    name  text := substr(p_field, length('fields.') + 1);
    op    text;
    val   text := format('($1 -> %s -> ''value'')', p_i);
    elems text;
    cands text;
    tim   text;
BEGIN
    IF p_field NOT LIKE 'fields.%' OR name !~ '^[a-z][a-z0-9_]{0,62}$' THEN
        RAISE EXCEPTION '% is not a form field (fields.<name>, lowercase letters, digits and underscores)', p_field USING ERRCODE = '22023';
    END IF;
    IF coalesce(p_kind, 'text') NOT IN ('text', 'number', 'time') THEN
        RAISE EXCEPTION '% is not a kind of form field value', p_kind USING ERRCODE = '22023';
    END IF;
    op := CASE p_op WHEN 'lt' THEN '<' WHEN 'lte' THEN '<=' WHEN 'gt' THEN '>' WHEN 'gte' THEN '>=' END;
    IF p_kind = 'time' AND (op IS NOT NULL OR p_op IN ('eq', 'ne')) THEN
        tim := format('(CASE WHEN (x.fields ->> %L) ~ ''^\d{4}-\d{2}-\d{2}$'' THEN ((x.fields ->> %L) || ''T00:00:00Z'')::timestamptz
                             WHEN (x.fields ->> %L) ~ ''^\d{4}-\d{2}-\d{2}T'' THEN (x.fields ->> %L)::timestamptz END)', name, name, name, name);
        RETURN format('%s %s (%s #>> ''{}'')::timestamptz', tim, coalesce(op, CASE p_op WHEN 'eq' THEN '=' ELSE 'IS DISTINCT FROM' END), val);
    ELSIF p_kind = 'number' AND op IS NOT NULL THEN
        RETURN format('(CASE WHEN jsonb_typeof(x.fields -> %L) = ''number'' THEN (x.fields ->> %L)::numeric END) %s (%s #>> ''{}'')::numeric',
                      name, name, op, val);
    ELSIF p_op IN ('eq', 'ne', 'in') THEN
        elems := CASE p_op WHEN 'in' THEN format('jsonb_array_elements_text(%s)', val) ELSE format('(SELECT %s #>> ''{}'')', val) END;
        cands := format('ARRAY(SELECT jsonb_build_object(%L, to_jsonb(e)) FROM %s AS v(e)
                               UNION ALL SELECT jsonb_build_object(%L, n) FROM (SELECT app_text_number(e) FROM %s AS v(e)) AS w(n) WHERE n IS NOT NULL)',
                        name, elems, name, elems);
        RETURN CASE p_op WHEN 'ne' THEN format('NOT (x.fields @> ANY (%s))', cands) ELSE format('x.fields @> ANY (%s)', cands) END;
    END IF;
    RAISE EXCEPTION '% cannot be compared with % (a % value): ranges take a number or a time', p_field, p_op, coalesce(p_kind, 'text') USING ERRCODE = '22023';
END
$$;
-- +goose StatementEnd

-- Finding records by a form field's value (an import matching ServiceNow numbers: query steps, lookups, count()) used
-- the GIN index on tasks.fields as the table's owner, but not as the app: row-level security checks every row of the
-- type before the field, so each lookup read every record of the type (seconds per page at a million incidents).
-- eq and in now find the candidates through the index in app_task_ids_matching, which keeps only what the caller may
-- see (app_sees_task, the read policy itself), and the query reads just those rows.
-- +goose StatementBegin
CREATE FUNCTION app_task_ids_matching(p_type text, p_cands jsonb[]) RETURNS SETOF uuid
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT t.id FROM tasks t
    WHERE t.type = p_type AND t.fields @> ANY (p_cands)
      AND app_sees_task(t.id, t.type, t.requester_id, t.assignee_id, t.assignment_group_id, true);
$$;
-- +goose StatementEnd

-- The condition for fields.<name> eq/in on records of p_type: the ids app_task_ids_matching finds, for candidates
-- built as app_form_field_condition builds them (text, and a number for text that is one).
-- +goose StatementBegin
CREATE FUNCTION app_form_field_ids(p_type text, p_field text, p_op text, p_i integer) RETURNS text
    LANGUAGE plpgsql IMMUTABLE SET search_path = public
    AS $$
DECLARE
    name  text := substr(p_field, length('fields.') + 1);
    val   text := format('($1 -> %s -> ''value'')', p_i);
    elems text;
BEGIN
    IF p_field NOT LIKE 'fields.%' OR name !~ '^[a-z][a-z0-9_]{0,62}$' THEN
        RAISE EXCEPTION '% is not a form field (fields.<name>, lowercase letters, digits and underscores)', p_field USING ERRCODE = '22023';
    END IF;
    IF p_op NOT IN ('eq', 'in') THEN
        RAISE EXCEPTION 'app_form_field_ids takes eq or in, not %', p_op USING ERRCODE = '22023';
    END IF;
    elems := CASE p_op WHEN 'in' THEN format('jsonb_array_elements_text(%s)', val) ELSE format('(SELECT %s #>> ''{}'')', val) END;
    -- An array, not IN (subquery): the planner then reads those rows by their key instead of every row of the type.
    RETURN format('x.id = ANY (ARRAY(SELECT app_task_ids_matching(%L, ARRAY(SELECT jsonb_build_object(%L, to_jsonb(e)) FROM %s AS v(e)
                   UNION ALL SELECT jsonb_build_object(%L, n) FROM (SELECT app_text_number(e) FROM %s AS v(e)) AS w(n) WHERE n IS NOT NULL))))',
                  p_type, name, elems, name, elems);
END
$$;
-- +goose StatementEnd

-- Deleting a record (docs/apps-platform.md §9.8): a hard delete, refused while other records point at it (its tasks,
-- the incidents and changes linked to a problem), with what was deleted kept here. History, comments, links, files and
-- clocks go with the record; this row is what remains: who deleted what, when, and the record as it was.
CREATE TABLE record_deletions (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    task_id      uuid NOT NULL,
    type         text NOT NULL,
    reference    text NOT NULL,
    title        text NOT NULL,
    -- The record's row, with its extension row (incident, change, request) under that name.
    record       jsonb NOT NULL,
    -- No foreign keys: the audit outlives the people in it.
    deleted_by   uuid,
    on_behalf_of uuid,
    deleted_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX record_deletions_at_idx ON record_deletions (deleted_at DESC);
CREATE INDEX record_deletions_type_idx ON record_deletions (type, deleted_at DESC);

-- Read by those who may delete records of the type; written only by the trigger below.
ALTER TABLE record_deletions ENABLE ROW LEVEL SECURITY;
CREATE POLICY record_deletions_select ON record_deletions FOR SELECT TO servicelater_app
    USING (app_can_record('read', type) AND app_can_record('delete', type));
REVOKE INSERT, UPDATE, DELETE ON record_deletions FROM servicelater_app;

-- Before the row goes (its extension row is still there): keep it, stop its runs, and tell those watching. The hint
-- says whether it was routed to a restricted group, because once it is gone the hub cannot look that up.
-- +goose StatementBegin
CREATE FUNCTION tasks_deleted() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
DECLARE
    snapshot jsonb := to_jsonb(OLD);
    restricted boolean := false;
BEGIN
    snapshot := snapshot
        || jsonb_strip_nulls(jsonb_build_object(
            'incident', (SELECT to_jsonb(i) - 'task_id' - 'type' FROM incidents i WHERE i.task_id = OLD.id),
            'change', (SELECT to_jsonb(c) - 'task_id' - 'type' FROM changes c WHERE c.task_id = OLD.id),
            'request', (SELECT to_jsonb(r) - 'task_id' - 'type' FROM requests r WHERE r.task_id = OLD.id)));
    INSERT INTO record_deletions (task_id, type, reference, title, record, deleted_by, on_behalf_of)
    SELECT OLD.id, OLD.type, coalesce(tt.prefix, '') || OLD.number::text, OLD.title, snapshot,
           app_current_user_id(), app_on_behalf_of()
    FROM (SELECT 1) one LEFT JOIN task_types tt ON tt.type = OLD.type;

    UPDATE workflow_executions
    SET status = 'cancelled', finished_at = now(), updated_at = now(), wake_at = NULL, error = 'its record was deleted'
    WHERE record_id = OLD.id AND status IN ('queued', 'running', 'waiting');

    IF OLD.assignment_group_id IS NOT NULL THEN
        SELECT g.restricted INTO restricted FROM groups g WHERE g.id = OLD.assignment_group_id;
    END IF;
    PERFORM pg_notify('ticket_changes', json_build_object(
        'op', 'DELETE', 'id', OLD.id, 'type', OLD.type, 'number', OLD.number, 'status', OLD.status,
        'requester_id', OLD.requester_id, 'assignee_id', OLD.assignee_id, 'restricted', coalesce(restricted, false))::text);
    RETURN OLD;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER tasks_deleted BEFORE DELETE ON tasks FOR EACH ROW EXECUTE FUNCTION tasks_deleted();

-- Comments can be corrected and removed (docs/apps-platform.md §6.5): its author edits a comment's text, which marks
-- it edited; those holding comments:delete remove one (comments_delete, 00007_records). Nothing else about a comment
-- changes: not who wrote it, its record, nor whether it is internal.

CREATE POLICY comments_update ON task_comments FOR UPDATE TO servicelater_app
    USING (author_id = app_current_user_id() AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id)
           AND (NOT internal OR app_can('comments:internal')))
    WITH CHECK (author_id = app_current_user_id());

-- +goose StatementBegin
CREATE FUNCTION comments_guard() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.task_id IS DISTINCT FROM OLD.task_id OR NEW.author_id IS DISTINCT FROM OLD.author_id
       OR NEW.on_behalf_of IS DISTINCT FROM OLD.on_behalf_of OR NEW.internal IS DISTINCT FROM OLD.internal
       OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
        RAISE EXCEPTION 'only a comment''s text can be changed' USING ERRCODE = 'check_violation',
            CONSTRAINT = 'task_comments_text_only';
    END IF;
    IF NEW.body IS DISTINCT FROM OLD.body THEN
        NEW.edited_at := now();
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER comments_guard BEFORE UPDATE ON task_comments FOR EACH ROW EXECUTE FUNCTION comments_guard();

-- Those reading the record hear of an edit or a removal as of a new comment: they fetch the comments again.
-- +goose StatementBegin
CREATE FUNCTION comments_notify_change() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
DECLARE
    c task_comments := coalesce(NEW, OLD);
BEGIN
    -- No hint when the record itself is being deleted (its comments go with it): there is nothing left to fetch.
    PERFORM pg_notify('comment_changes', json_build_object(
        'op', TG_OP, 'id', c.id, 'ticket_id', c.task_id, 'internal', c.internal,
        'requester_id', t.requester_id, 'type', t.type)::text)
    FROM tasks t WHERE t.id = c.task_id;
    RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER comments_notify_change AFTER UPDATE OR DELETE ON task_comments
    FOR EACH ROW EXECUTE FUNCTION comments_notify_change();

-- Apps' tables (docs/apps-platform.md §8.5): reference data an app defines (tables/<name>.yaml), such as the customers
-- app's companies. Every row of every table lives here, named by its table, its fields as JSON (checked by the table's
-- definition in Go, as a CMDB item's are by its class), so an app never changes the schema. A row is named by its
-- display field, unique in its table (case aside). Reading takes data:read:<table>, changing data:write:<table> (or
-- data:<verb>:* for every table). No foreign key to the table's definition: rows outlive an uninstall, as records of
-- a retired type do, and come back with a reinstall.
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

-- Reference fields (docs/apps-platform.md §8.1, "Reference fields"): a field of a form, a table or a CMDB class that
-- points at a person, a group or a row of an app's table, holding its id. Two SECURITY DEFINER functions, so a
-- reference works for whoever may see what holds it, not only for those who may read what it points at: whether the
-- one it points at exists (a save refuses a reference to nothing), and the names to show for references a reader has.
-- Names only, by id: nothing is listed, so nothing new is found this way.

-- +goose StatementBegin
CREATE FUNCTION app_reference_exists(p_to text, p_id uuid) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT CASE
        WHEN p_to = 'person' THEN EXISTS (SELECT 1 FROM users u WHERE u.id = p_id AND u.app_name IS NULL AND u.deactivated_at IS NULL)
        WHEN p_to = 'group' THEN EXISTS (SELECT 1 FROM groups g WHERE g.id = p_id)
        WHEN p_to = 'organization' THEN EXISTS (SELECT 1 FROM organizations o WHERE o.id = p_id)
        WHEN p_to LIKE 'table:%' THEN EXISTS (SELECT 1 FROM app_rows r WHERE r.id = p_id AND r.table_name = substr(p_to, 7))
        ELSE false
    END
$$;
-- +goose StatementEnd

-- The name of each person, group and row given by id (those that no longer exist are left out), and the key a CSV
-- file names it by: a person's email (everyone signed in reads the directory already), a group's or row's name.
-- +goose StatementBegin
CREATE FUNCTION app_reference_labels(p_people uuid[], p_groups uuid[], p_rows uuid[]) RETURNS TABLE (id uuid, label text, key text)
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT u.id, u.name, u.email FROM users u WHERE u.id = ANY(p_people) AND u.app_name IS NULL
    UNION ALL SELECT g.id, g.name, g.name FROM groups g WHERE g.id = ANY(p_groups)
    UNION ALL SELECT r.id, r.display, r.display FROM app_rows r WHERE r.id = ANY(p_rows)
    UNION ALL SELECT o.id, o.name, o.name FROM organizations o WHERE o.id = ANY(p_rows)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_reference_exists(text, uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION app_reference_labels(uuid[], uuid[], uuid[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_reference_exists(text, uuid) TO servicelater_app;
GRANT EXECUTE ON FUNCTION app_reference_labels(uuid[], uuid[], uuid[]) TO servicelater_app;

-- +goose Down
DROP FUNCTION app_shared_task_ids();
DROP FUNCTION app_reference_labels(uuid[], uuid[], uuid[]);
DROP FUNCTION app_reference_exists(text, uuid);
DROP TABLE app_rows;
DROP FUNCTION app_rows_touch();
DROP TRIGGER comments_notify_change ON task_comments;
DROP FUNCTION comments_notify_change();
DROP TRIGGER comments_guard ON task_comments;
DROP FUNCTION comments_guard();
DROP POLICY comments_update ON task_comments;
DROP TRIGGER tasks_deleted ON tasks;
DROP FUNCTION tasks_deleted();
DROP TABLE record_deletions;
DROP FUNCTION app_form_field_ids(text, text, text, integer);
DROP FUNCTION app_task_ids_matching(text, jsonb[]);
DROP FUNCTION app_form_field_condition(text, text, text, integer);
DROP FUNCTION app_text_number(text);
DROP TABLE task_comment_mentions;
DROP TABLE task_comments;
DROP FUNCTION comments_notify();
DROP TABLE requests;
DROP TABLE changes;
DROP TABLE incidents;
DROP TABLE task_shares;
DROP TABLE tasks;
DROP FUNCTION app_task_share(uuid);
DROP FUNCTION app_user_task_share(uuid, uuid);
DROP FUNCTION app_user_sees_task(uuid, text, uuid, uuid, uuid, uuid);
DROP FUNCTION tasks_notify_problem();
DROP FUNCTION problem_link_notify();
DROP FUNCTION extension_touch_task();
DROP FUNCTION tasks_notify_parent();
DROP FUNCTION task_link_notify();
DROP FUNCTION task_notify(uuid);
DROP FUNCTION tasks_touch_and_notify();
DROP FUNCTION app_effective_at();
DROP FUNCTION tasks_assign_number();
DROP FUNCTION app_user_sees_task(uuid, text, uuid, uuid, uuid);
DROP FUNCTION app_sees_task(uuid, text, uuid, uuid, uuid, boolean);
DROP FUNCTION app_mark_saving(uuid);
DROP FUNCTION app_anyone_may_file(text);
-- Back to 00004_access's app_permissions_of, without the private-type markers.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_permissions_of(p_user uuid) RETURNS text[]
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT coalesce(array_agg(DISTINCT perm ORDER BY perm), '{}')
    FROM users u
    JOIN LATERAL (
        SELECT unnest(r.permissions) AS perm FROM roles r WHERE r.name = u.role AND u.app_name IS NULL
        UNION
        SELECT unnest(r.permissions) FROM role_grants g JOIN roles r ON r.name = g.role
        WHERE u.app_name IS NULL
          AND (g.user_id = u.id OR g.group_id IN (SELECT m.group_id FROM group_members m WHERE m.user_id = u.id))
        UNION
        SELECT jsonb_array_elements_text(a.manifest -> 'permissions') FROM apps a
        WHERE a.name = u.app_name AND jsonb_typeof(a.manifest -> 'permissions') = 'array'
    ) p ON true
    WHERE u.id = p_user AND u.deactivated_at IS NULL;
$$;
-- +goose StatementEnd
DROP TABLE app_record_access;
DROP TABLE task_types;
DROP FUNCTION task_types_create_sequence();
-- The numbering sequences task_types_create_sequence made.
-- +goose StatementBegin
DO $$
DECLARE s record;
BEGIN
    FOR s IN SELECT sequencename FROM pg_sequences WHERE schemaname = 'public' AND sequencename LIKE 'task\_number\_%' LOOP
        EXECUTE format('DROP SEQUENCE %I', s.sequencename);
    END LOOP;
END
$$;
-- +goose StatementEnd
