-- +goose Up
-- Organizations bound records too (docs/apps-platform.md §8.8). Until now a record's organization changed nothing
-- about who saw it: anyone holding records:read:<type> read every organization's records, so a customer's person
-- given the agent role read every other customer's incidents. Now a permission over a whole type reaches only the
-- records of the holder's own organization; the provider's people (no organization) and app principals are unchanged.
-- Being the requester and a share (to a group one is in) still reach any record: that is how a customer sees their
-- own tickets and how an app shares across.

-- Whether a type-wide permission (records:<verb>:<type>) held by someone of p_reader_org reaches a record of
-- p_record_org: always for the provider's people, otherwise only their own organization's records (not the provider's).
-- +goose StatementBegin
CREATE FUNCTION app_record_in_reach(p_reader_org uuid, p_record_org uuid) RETURNS boolean
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$ SELECT p_reader_org IS NULL OR p_record_org IS NOT DISTINCT FROM p_reader_org $$;
-- +goose StatementEnd

-- A record's organization, whoever asks (for app_sees_task's callers that have only the record's id).
-- +goose StatementBegin
CREATE FUNCTION app_task_org(p_id uuid) RETURNS uuid
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$ SELECT organization_id FROM tasks WHERE id = p_id $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_task_org(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_task_org(uuid) TO servicelater_app;

-- app_sees_task with the record's organization: what the policies on tasks use, from the row itself.
-- +goose StatementBegin
CREATE FUNCTION app_sees_task(p_id uuid, p_type text, p_requester uuid, p_assignee uuid, p_group uuid, p_org uuid,
                              p_saving boolean)
    RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT (p_saving AND position(',' || p_id::text || ',' IN coalesce(current_setting('app.saving', true), ',')) > 0)
        OR app_record_visible(app_current_user_id(), p_requester, p_assignee, p_group,
                              app_can_record('read', p_type) AND app_record_in_reach(app_current_org(), p_org),
                              coalesce(current_setting('app.hidden_groups', true), ','),
                              coalesce(current_setting('app.share_groups', true), ',') <> ',' AND app_task_share(p_id) IS NOT NULL)
$$;
-- +goose StatementEnd

-- The old form (no organization) keeps its callers (app_notify, StillSees, app_task_ids_matching...) right: it looks
-- the record's organization up, only for someone in an organization.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_sees_task(p_id uuid, p_type text, p_requester uuid, p_assignee uuid, p_group uuid, p_saving boolean)
    RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT app_sees_task(p_id, p_type, p_requester, p_assignee, p_group,
                         CASE WHEN app_current_org() IS NOT NULL THEN app_task_org(p_id) END, p_saving)
$$;
-- +goose StatementEnd

-- Whether someone else sees a record (a notification's recipient, a mention): the same boundary, from their own
-- organization. Without the record's id, someone in an organization is not reached by their type permission.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_user_sees_task(p_user uuid, p_type text, p_requester uuid, p_assignee uuid, p_group uuid, p_id uuid)
    RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    WITH actor AS MATERIALIZED (SELECT app_permissions_of(p_user) AS perms,
                                       (SELECT u.organization_id FROM users u WHERE u.id = p_user) AS org)
    SELECT app_record_visible(p_user, p_requester, p_assignee, p_group,
               app_record_permission(',' || array_to_string(perms, ',') || ',', 'read', p_type)
                   AND app_record_in_reach(org, CASE WHEN org IS NOT NULL AND p_id IS NOT NULL
                                                     THEN (SELECT t.organization_id FROM tasks t WHERE t.id = p_id) END),
               app_hidden_groups_of(p_user, perms), p_id IS NOT NULL AND app_user_task_share(p_user, p_id) IS NOT NULL)
    FROM actor
$$;
-- +goose StatementEnd

-- Filing, changing and deleting by type permission stay inside one's organization too. A work share still reaches
-- any record (moving one to another organization is refused in Go: a work share is not enough).
ALTER POLICY tasks_select ON tasks
    USING (app_sees_task(id, type, requester_id, assignee_id, assignment_group_id, organization_id, true));
ALTER POLICY tasks_insert ON tasks
    WITH CHECK ((app_can_record('create', type) OR app_anyone_may_file(type))
                AND (requester_id = app_current_user_id() OR app_can_record('update', type))
                AND app_record_in_reach(app_current_org(), organization_id));
ALTER POLICY tasks_update ON tasks
    USING ((app_can_record('update', type) AND app_record_in_reach(app_current_org(), organization_id)
            AND app_sees_task(id, type, requester_id, assignee_id, assignment_group_id, organization_id, true))
           OR app_task_share(id) = 'work')
    WITH CHECK ((app_can_record('update', type) AND app_record_in_reach(app_current_org(), organization_id))
                OR app_task_share(id) = 'work');
ALTER POLICY tasks_delete ON tasks
    USING (app_can_record('delete', type) AND app_record_in_reach(app_current_org(), organization_id)
           AND app_sees_task(id, type, requester_id, assignee_id, assignment_group_id, organization_id, false));

-- The query view follows (the asker's organization from the directory, never a session setting).
CREATE OR REPLACE VIEW query.records WITH (security_barrier) AS
    SELECT t.id, tt.prefix || t.number::text AS reference, t.type, t.number, t.title, t.description, t.status,
           t.state_category, t.priority, t.requester_id, t.assignee_id, t.assignment_group_id, t.parent_id, t.fields,
           t.created_at, t.updated_at, t.organization_id
    FROM app_query_identity() me
    JOIN tasks t ON app_record_visible(me.user_id, t.requester_id, t.assignee_id, t.assignment_group_id,
        app_record_permission(me.perms, 'read', t.type)
            AND app_record_in_reach((SELECT u.organization_id FROM users u WHERE u.id = me.user_id), t.organization_id),
        me.hidden,
        EXISTS (SELECT FROM task_shares s JOIN group_members m ON m.group_id = s.group_id
                WHERE s.task_id = t.id AND m.user_id = me.user_id))
    JOIN task_types tt ON tt.type = t.type;

-- A deleted record's hint carries its organization, so the hub tells only those it reached (it cannot look it up).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION tasks_deleted() RETURNS trigger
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
        'requester_id', OLD.requester_id, 'assignee_id', OLD.assignee_id, 'restricted', coalesce(restricted, false),
        'organization_id', OLD.organization_id)::text);
    RETURN OLD;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION tasks_deleted() RETURNS trigger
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

CREATE OR REPLACE VIEW query.records WITH (security_barrier) AS
    SELECT t.id, tt.prefix || t.number::text AS reference, t.type, t.number, t.title, t.description, t.status,
           t.state_category, t.priority, t.requester_id, t.assignee_id, t.assignment_group_id, t.parent_id, t.fields,
           t.created_at, t.updated_at, t.organization_id
    FROM app_query_identity() me
    JOIN tasks t ON app_record_visible(me.user_id, t.requester_id, t.assignee_id, t.assignment_group_id,
        app_record_permission(me.perms, 'read', t.type), me.hidden,
        EXISTS (SELECT FROM task_shares s JOIN group_members m ON m.group_id = s.group_id
                WHERE s.task_id = t.id AND m.user_id = me.user_id))
    JOIN task_types tt ON tt.type = t.type;

ALTER POLICY tasks_select ON tasks
    USING (app_sees_task(id, type, requester_id, assignee_id, assignment_group_id, true));
ALTER POLICY tasks_insert ON tasks
    WITH CHECK ((app_can_record('create', type) OR app_anyone_may_file(type))
                AND (requester_id = app_current_user_id() OR app_can_record('update', type)));
ALTER POLICY tasks_update ON tasks
    USING ((app_can_record('update', type) AND app_sees_task(id, type, requester_id, assignee_id, assignment_group_id, true))
           OR app_task_share(id) = 'work')
    WITH CHECK (app_can_record('update', type) OR app_task_share(id) = 'work');
ALTER POLICY tasks_delete ON tasks
    USING (app_can_record('delete', type) AND app_sees_task(id, type, requester_id, assignee_id, assignment_group_id, false));

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_user_sees_task(p_user uuid, p_type text, p_requester uuid, p_assignee uuid, p_group uuid, p_id uuid)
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

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_sees_task(p_id uuid, p_type text, p_requester uuid, p_assignee uuid, p_group uuid, p_saving boolean)
    RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT (p_saving AND position(',' || p_id::text || ',' IN coalesce(current_setting('app.saving', true), ',')) > 0)
        OR app_record_visible(app_current_user_id(), p_requester, p_assignee, p_group,
                              app_can_record('read', p_type), coalesce(current_setting('app.hidden_groups', true), ','),
                              coalesce(current_setting('app.share_groups', true), ',') <> ',' AND app_task_share(p_id) IS NOT NULL)
$$;
-- +goose StatementEnd

DROP FUNCTION app_sees_task(uuid, text, uuid, uuid, uuid, uuid, boolean);
DROP FUNCTION app_task_org(uuid);
DROP FUNCTION app_record_in_reach(uuid, uuid);
