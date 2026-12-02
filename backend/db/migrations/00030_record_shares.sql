-- +goose Up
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
CREATE INDEX task_shares_group_idx ON task_shares (group_id);

-- The caller's share of a record: work, read, or null. SECURITY DEFINER: it is part of the tasks read policy, and
-- reading task_shares under RLS from there would recurse. Costly on purpose, so the planner tries it last.
-- +goose StatementBegin
CREATE FUNCTION app_task_share(p_id uuid) RETURNS text
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public COST 1000
    AS $$
    SELECT max(s.access) FROM task_shares s
      JOIN group_members m ON m.group_id = s.group_id AND m.user_id = app_current_user_id()
     WHERE s.task_id = p_id
$$;
-- +goose StatementEnd
-- The same, for someone other than the caller (who gets a notification, say).
-- +goose StatementBegin
CREATE FUNCTION app_user_task_share(p_user uuid, p_id uuid) RETURNS text
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public COST 1000
    AS $$
    SELECT max(s.access) FROM task_shares s
      JOIN group_members m ON m.group_id = s.group_id AND m.user_id = p_user
     WHERE s.task_id = p_id
$$;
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

-- Each transaction knows which of the person's groups have shares (see app_sees_task).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_begin(p_user uuid) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    PERFORM set_config('app.current_user_id', p_user::text, true);
    PERFORM set_config('app.permissions', ',' || array_to_string(app_permissions_of(p_user), ',') || ',', true);
    PERFORM set_config('app.on_behalf_of', '', true);
    PERFORM set_config('app.hidden_groups', app_hidden_groups_of(p_user), true);
    PERFORM set_config('app.saving', ',', true);
    -- The person's groups that have any record shared with them: almost always none, and then the read policy never
    -- looks at shares (app_sees_task).
    PERFORM set_config('app.share_groups', ',' || coalesce((SELECT string_agg(DISTINCT m.group_id::text, ',')
        FROM group_members m WHERE m.user_id = p_user AND EXISTS (SELECT 1 FROM task_shares s WHERE s.group_id = m.group_id)), '') || ',', true);
END
$$;
-- +goose StatementEnd

-- Who sees a record: as before, or a member of a group it is shared with (looked at only for someone in a group
-- that has shares).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_sees_task(p_id uuid, p_type text, p_requester uuid, p_assignee uuid, p_group uuid, p_saving boolean)
    RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT p_requester = app_current_user_id()
        OR (p_saving AND position(',' || p_id::text || ',' IN coalesce(current_setting('app.saving', true), ',')) > 0)
        OR (app_can_record('read', p_type)
            AND (p_group IS NULL
                 OR p_assignee = app_current_user_id()
                 OR position(',' || p_group::text || ',' IN coalesce(current_setting('app.hidden_groups', true), ',')) = 0))
        OR (coalesce(current_setting('app.share_groups', true), ',') <> ',' AND app_task_share(p_id) IS NOT NULL);
$$;
-- +goose StatementEnd

-- The same for someone else, with the record's id (shares are per record).
-- +goose StatementBegin
CREATE FUNCTION app_user_sees_task(p_user uuid, p_type text, p_requester uuid, p_assignee uuid, p_group uuid, p_id uuid)
    RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT app_user_sees_task(p_user, p_type, p_requester, p_assignee, p_group)
        OR app_user_task_share(p_user, p_id) IS NOT NULL;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_user_sees_task(uuid, text, uuid, uuid, uuid, uuid) FROM PUBLIC;

-- Changing a record: records:update for its type, or a work share of it.
DROP POLICY tasks_update ON tasks;
CREATE POLICY tasks_update ON tasks FOR UPDATE TO servicelater_app
    USING ((app_can_record('update', type) AND app_sees_task(id, type, requester_id, assignee_id, assignment_group_id, true))
           OR app_task_share(id) = 'work')
    WITH CHECK (app_can_record('update', type) OR app_task_share(id) = 'work');
DROP POLICY incidents_update ON incidents;
CREATE POLICY incidents_update ON incidents FOR UPDATE TO servicelater_app
    USING ((app_can_record('update', 'incident') OR app_task_share(task_id) = 'work') AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id))
    WITH CHECK (app_can_record('update', 'incident') OR app_task_share(task_id) = 'work');
DROP POLICY changes_update ON changes;
CREATE POLICY changes_update ON changes FOR UPDATE TO servicelater_app
    USING ((app_can_record('update', 'change') OR app_task_share(task_id) = 'work') AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id))
    WITH CHECK (app_can_record('update', 'change') OR app_task_share(task_id) = 'work');
DROP POLICY attachments_insert ON attachments;
CREATE POLICY attachments_insert ON attachments FOR INSERT TO servicelater_app
    WITH CHECK (created_by = app_current_user_id() AND status = 'pending'
                AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id
                            AND (t.requester_id = app_current_user_id() OR app_can_record('update', t.type)
                                 OR app_task_share(t.id) = 'work')));
DROP POLICY attachments_delete ON attachments;
CREATE POLICY attachments_delete ON attachments FOR DELETE TO servicelater_app
    USING (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id
                   AND (created_by = app_current_user_id() OR app_can_record('update', t.type) OR app_task_share(t.id) = 'work')));

-- Notifications reach those a record is shared with too.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_notify(p_users uuid[], p_task uuid, p_app text, p_template text) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
DECLARE
    actor uuid := app_current_user_id();
    behalf uuid := app_on_behalf_of();
    recipient uuid;
    sent integer := 0;
BEGIN
    IF actor IS NULL OR NOT EXISTS (
        SELECT 1 FROM tasks t WHERE t.id = p_task
           AND app_sees_task(t.id, t.type, t.requester_id, t.assignee_id, t.assignment_group_id, true)) THEN
        RAISE EXCEPTION 'not allowed to notify about this record' USING ERRCODE = '42501';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM app_definitions
                   WHERE app_name = p_app AND kind = 'notification' AND name = p_template AND current) THEN
        RAISE EXCEPTION 'no notification template %/%', p_app, p_template USING ERRCODE = '22023';
    END IF;
    IF coalesce(array_length(p_users, 1), 0) > 1000 THEN
        RAISE EXCEPTION 'a notification may go to at most 1000 people' USING ERRCODE = '22023';
    END IF;
    FOR recipient IN
        SELECT DISTINCT u.id
          FROM unnest(p_users) AS r(id)
          JOIN users u ON u.id = r.id
          JOIN tasks t ON t.id = p_task
         WHERE u.id <> actor
           AND (u.id IS DISTINCT FROM behalf OR current_setting('app.workflow_step', true) = 'on')
           AND u.app_name IS NULL
           AND u.deactivated_at IS NULL
           AND app_user_sees_task(u.id, t.type, t.requester_id, t.assignee_id, t.assignment_group_id, t.id)
    LOOP
        INSERT INTO notifications (user_id, kind, task_id, app, template, actor_id)
        VALUES (recipient, 'template', p_task, p_app, p_template, coalesce(behalf, actor));
        PERFORM pg_notify('notification_changes', json_build_object('user_id', recipient)::text);
        sent := sent + 1;
    END LOOP;
    RETURN sent;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_notify_comment(p_users uuid[], p_task uuid, p_comment uuid, p_app text, p_template text) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
DECLARE
    actor uuid := app_current_user_id();
    behalf uuid := app_on_behalf_of();
    is_internal boolean;
    recipient uuid;
    sent integer := 0;
BEGIN
    IF actor IS NULL OR NOT EXISTS (
        SELECT 1 FROM tasks t WHERE t.id = p_task
           AND app_sees_task(t.id, t.type, t.requester_id, t.assignee_id, t.assignment_group_id, true)) THEN
        RAISE EXCEPTION 'not allowed to notify about this record' USING ERRCODE = '42501';
    END IF;
    SELECT c.internal INTO is_internal FROM task_comments c WHERE c.id = p_comment AND c.task_id = p_task;
    IF NOT FOUND OR (is_internal AND NOT app_can('comments:internal')) THEN
        RAISE EXCEPTION 'not allowed to notify about this comment' USING ERRCODE = '42501';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM app_definitions
                   WHERE app_name = p_app AND kind = 'notification' AND name = p_template AND current) THEN
        RAISE EXCEPTION 'no notification template %/%', p_app, p_template USING ERRCODE = '22023';
    END IF;
    IF coalesce(array_length(p_users, 1), 0) > 1000 THEN
        RAISE EXCEPTION 'a notification may go to at most 1000 people' USING ERRCODE = '22023';
    END IF;
    FOR recipient IN
        SELECT DISTINCT u.id
          FROM unnest(p_users) AS r(id)
          JOIN users u ON u.id = r.id
          JOIN tasks t ON t.id = p_task
         WHERE u.id <> actor
           AND (u.id IS DISTINCT FROM behalf OR current_setting('app.workflow_step', true) = 'on')
           AND u.app_name IS NULL
           AND u.deactivated_at IS NULL
           AND app_user_sees_task(u.id, t.type, t.requester_id, t.assignee_id, t.assignment_group_id, t.id)
           AND (NOT is_internal OR app_user_can(u.id, 'comments:internal'))
    LOOP
        INSERT INTO notifications (user_id, kind, task_id, comment_id, app, template, actor_id)
        VALUES (recipient, 'template', p_task, p_comment, p_app, p_template, coalesce(behalf, actor));
        PERFORM pg_notify('notification_changes', json_build_object('user_id', recipient)::text);
        sent := sent + 1;
    END LOOP;
    RETURN sent;
END
$$;
-- +goose StatementEnd

-- The query views see what the API does: records shared with a group the identity is in too.
CREATE OR REPLACE VIEW query.records WITH (security_barrier) AS
    SELECT t.id, tt.prefix || t.number::text AS reference, t.type, t.number, t.title, t.description, t.status,
           t.state_category, t.priority, t.requester_id, t.assignee_id, t.assignment_group_id, t.parent_id, t.fields,
           t.created_at, t.updated_at
    FROM app_query_identity() me
    JOIN tasks t ON t.requester_id = me.user_id
        OR ((position(',records:read:' || t.type || ',' IN me.perms) > 0
             OR (position(',records:read:*,' IN me.perms) > 0 AND position(',!private:' || t.type || ',' IN me.perms) = 0))
            AND (t.assignment_group_id IS NULL
                 OR t.assignee_id = me.user_id
                 OR position(',' || t.assignment_group_id::text || ',' IN me.hidden) = 0))
        OR EXISTS (SELECT 1 FROM task_shares s JOIN group_members m ON m.group_id = s.group_id
                   WHERE s.task_id = t.id AND m.user_id = me.user_id)
    JOIN task_types tt ON tt.type = t.type;

-- History: sharing and unsharing, always recorded (field share, the group's id and the access as the value).
-- +goose StatementBegin
CREATE FUNCTION task_shares_history() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    IF TG_OP = 'DELETE' AND NOT EXISTS (SELECT 1 FROM tasks t WHERE t.id = OLD.task_id) THEN
        RETURN NULL; -- the record itself is going: its deletion is what is recorded
    END IF;
    IF TG_OP = 'INSERT' THEN
        PERFORM app_history('task', NEW.task_id, 'linked', 'share', NULL, jsonb_build_object('group_id', NEW.group_id, 'access', NEW.access));
    ELSIF TG_OP = 'DELETE' THEN
        PERFORM app_history('task', OLD.task_id, 'unlinked', 'share', jsonb_build_object('group_id', OLD.group_id, 'access', OLD.access), NULL);
    ELSIF NEW.access IS DISTINCT FROM OLD.access THEN
        PERFORM app_history('task', NEW.task_id, 'changed', 'share', jsonb_build_object('group_id', OLD.group_id, 'access', OLD.access),
            jsonb_build_object('group_id', NEW.group_id, 'access', NEW.access));
    END IF;
    PERFORM task_notify(coalesce(NEW.task_id, OLD.task_id));
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER task_shares_history AFTER INSERT OR UPDATE OR DELETE ON task_shares FOR EACH ROW EXECUTE FUNCTION task_shares_history();

-- +goose Down
CREATE OR REPLACE VIEW query.records WITH (security_barrier) AS
    SELECT t.id, tt.prefix || t.number::text AS reference, t.type, t.number, t.title, t.description, t.status,
           t.state_category, t.priority, t.requester_id, t.assignee_id, t.assignment_group_id, t.parent_id, t.fields,
           t.created_at, t.updated_at
    FROM app_query_identity() me
    JOIN tasks t ON t.requester_id = me.user_id
        OR ((position(',records:read:' || t.type || ',' IN me.perms) > 0
             OR (position(',records:read:*,' IN me.perms) > 0 AND position(',!private:' || t.type || ',' IN me.perms) = 0))
            AND (t.assignment_group_id IS NULL
                 OR t.assignee_id = me.user_id
                 OR position(',' || t.assignment_group_id::text || ',' IN me.hidden) = 0))
    JOIN task_types tt ON tt.type = t.type;
DROP TRIGGER task_shares_history ON task_shares;
DROP FUNCTION task_shares_history();
DELETE FROM record_history WHERE subject = 'task' AND field = 'share';
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_notify(p_users uuid[], p_task uuid, p_app text, p_template text) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
DECLARE
    actor uuid := app_current_user_id();
    behalf uuid := app_on_behalf_of();
    recipient uuid;
    sent integer := 0;
BEGIN
    IF actor IS NULL OR NOT EXISTS (
        SELECT 1 FROM tasks t WHERE t.id = p_task
           AND app_sees_task(t.id, t.type, t.requester_id, t.assignee_id, t.assignment_group_id, true)) THEN
        RAISE EXCEPTION 'not allowed to notify about this record' USING ERRCODE = '42501';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM app_definitions
                   WHERE app_name = p_app AND kind = 'notification' AND name = p_template AND current) THEN
        RAISE EXCEPTION 'no notification template %/%', p_app, p_template USING ERRCODE = '22023';
    END IF;
    IF coalesce(array_length(p_users, 1), 0) > 1000 THEN
        RAISE EXCEPTION 'a notification may go to at most 1000 people' USING ERRCODE = '22023';
    END IF;
    FOR recipient IN
        SELECT DISTINCT u.id
          FROM unnest(p_users) AS r(id)
          JOIN users u ON u.id = r.id
          JOIN tasks t ON t.id = p_task
         WHERE u.id <> actor
           AND (u.id IS DISTINCT FROM behalf OR current_setting('app.workflow_step', true) = 'on')
           AND u.app_name IS NULL
           AND u.deactivated_at IS NULL
           AND app_user_sees_task(u.id, t.type, t.requester_id, t.assignee_id, t.assignment_group_id)
    LOOP
        INSERT INTO notifications (user_id, kind, task_id, app, template, actor_id)
        VALUES (recipient, 'template', p_task, p_app, p_template, coalesce(behalf, actor));
        PERFORM pg_notify('notification_changes', json_build_object('user_id', recipient)::text);
        sent := sent + 1;
    END LOOP;
    RETURN sent;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_notify_comment(p_users uuid[], p_task uuid, p_comment uuid, p_app text, p_template text) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
DECLARE
    actor uuid := app_current_user_id();
    behalf uuid := app_on_behalf_of();
    is_internal boolean;
    recipient uuid;
    sent integer := 0;
BEGIN
    IF actor IS NULL OR NOT EXISTS (
        SELECT 1 FROM tasks t WHERE t.id = p_task
           AND app_sees_task(t.id, t.type, t.requester_id, t.assignee_id, t.assignment_group_id, true)) THEN
        RAISE EXCEPTION 'not allowed to notify about this record' USING ERRCODE = '42501';
    END IF;
    SELECT c.internal INTO is_internal FROM task_comments c WHERE c.id = p_comment AND c.task_id = p_task;
    IF NOT FOUND OR (is_internal AND NOT app_can('comments:internal')) THEN
        RAISE EXCEPTION 'not allowed to notify about this comment' USING ERRCODE = '42501';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM app_definitions
                   WHERE app_name = p_app AND kind = 'notification' AND name = p_template AND current) THEN
        RAISE EXCEPTION 'no notification template %/%', p_app, p_template USING ERRCODE = '22023';
    END IF;
    IF coalesce(array_length(p_users, 1), 0) > 1000 THEN
        RAISE EXCEPTION 'a notification may go to at most 1000 people' USING ERRCODE = '22023';
    END IF;
    FOR recipient IN
        SELECT DISTINCT u.id
          FROM unnest(p_users) AS r(id)
          JOIN users u ON u.id = r.id
          JOIN tasks t ON t.id = p_task
         WHERE u.id <> actor
           AND (u.id IS DISTINCT FROM behalf OR current_setting('app.workflow_step', true) = 'on')
           AND u.app_name IS NULL
           AND u.deactivated_at IS NULL
           AND app_user_sees_task(u.id, t.type, t.requester_id, t.assignee_id, t.assignment_group_id)
           AND (NOT is_internal OR app_user_can(u.id, 'comments:internal'))
    LOOP
        INSERT INTO notifications (user_id, kind, task_id, comment_id, app, template, actor_id)
        VALUES (recipient, 'template', p_task, p_comment, p_app, p_template, coalesce(behalf, actor));
        PERFORM pg_notify('notification_changes', json_build_object('user_id', recipient)::text);
        sent := sent + 1;
    END LOOP;
    RETURN sent;
END
$$;
-- +goose StatementEnd

DROP POLICY attachments_delete ON attachments;
CREATE POLICY attachments_delete ON attachments FOR DELETE TO servicelater_app
    USING (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id
                   AND (created_by = app_current_user_id() OR app_can_record('update', t.type))));
DROP POLICY attachments_insert ON attachments;
CREATE POLICY attachments_insert ON attachments FOR INSERT TO servicelater_app
    WITH CHECK (created_by = app_current_user_id() AND status = 'pending'
                AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id
                            AND (t.requester_id = app_current_user_id() OR app_can_record('update', t.type))));
DROP POLICY changes_update ON changes;
CREATE POLICY changes_update ON changes FOR UPDATE TO servicelater_app
    USING (app_can_record('update', 'change') AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id))
    WITH CHECK (app_can_record('update', 'change'));
DROP POLICY incidents_update ON incidents;
CREATE POLICY incidents_update ON incidents FOR UPDATE TO servicelater_app
    USING (app_can_record('update', 'incident') AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id))
    WITH CHECK (app_can_record('update', 'incident'));
DROP POLICY tasks_update ON tasks;
CREATE POLICY tasks_update ON tasks FOR UPDATE TO servicelater_app
    USING (app_can_record('update', type) AND app_sees_task(id, type, requester_id, assignee_id, assignment_group_id, true))
    WITH CHECK (app_can_record('update', type));
DROP FUNCTION app_user_sees_task(uuid, text, uuid, uuid, uuid, uuid);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_sees_task(p_id uuid, p_type text, p_requester uuid, p_assignee uuid, p_group uuid, p_saving boolean)
    RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT p_requester = app_current_user_id()
        OR (p_saving AND position(',' || p_id::text || ',' IN coalesce(current_setting('app.saving', true), ',')) > 0)
        OR (app_can_record('read', p_type)
            AND (p_group IS NULL
                 OR p_assignee = app_current_user_id()
                 OR position(',' || p_group::text || ',' IN coalesce(current_setting('app.hidden_groups', true), ',')) = 0));
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_begin(p_user uuid) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    PERFORM set_config('app.current_user_id', p_user::text, true);
    PERFORM set_config('app.permissions', ',' || array_to_string(app_permissions_of(p_user), ',') || ',', true);
    PERFORM set_config('app.on_behalf_of', '', true);
    PERFORM set_config('app.hidden_groups', app_hidden_groups_of(p_user), true);
    PERFORM set_config('app.saving', ',', true);
END
$$;
-- +goose StatementEnd
DROP TABLE task_shares;
DROP FUNCTION app_user_task_share(uuid, uuid);
DROP FUNCTION app_task_share(uuid);
