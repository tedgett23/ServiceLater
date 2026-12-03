-- +goose Up
-- Permission matching and ordinary record reads are scalar SQL expressions so Postgres can
-- inline them. The caller supplies the effective identity; the predicate reads no session
-- settings or tables. Both read and work shares grant ordinary read access.

-- +goose StatementBegin
CREATE FUNCTION app_record_permission(p_perms text, p_verb text, p_type text) RETURNS boolean
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$
    SELECT position(',records:' || p_verb || ':' || p_type || ',' IN p_perms) > 0
        OR (position(',records:' || p_verb || ':*,' IN p_perms) > 0
            AND position(',!private:' || p_type || ',' IN p_perms) = 0)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_can_record(p_verb text, p_type text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT app_record_permission(coalesce(current_setting('app.permissions', true), ''), p_verb, p_type)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_user_can_record(p_user uuid, p_verb text, p_type text) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT app_record_permission(',' || array_to_string(app_permissions_of(p_user), ',') || ',', p_verb, p_type)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_record_visible(p_user uuid, p_requester uuid, p_assignee uuid, p_group uuid,
                                   p_reads_type boolean, p_hidden text, p_shared boolean) RETURNS boolean
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$
    SELECT p_requester = p_user
        OR (p_reads_type AND (p_group IS NULL OR p_assignee = p_user
                              OR position(',' || p_group::text || ',' IN p_hidden) = 0))
        OR p_shared
$$;
-- +goose StatementEnd

-- Derive hidden groups from the same effective permissions used for type reads, including
-- a narrowed key. Reuse the permissions already loaded for this identity.

-- +goose StatementBegin
CREATE FUNCTION app_hidden_groups_of(p_user uuid, p_perms text[]) RETURNS text
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT CASE WHEN 'restricted:read' = ANY (p_perms) THEN ','
        ELSE ',' || coalesce((SELECT string_agg(g.id::text, ',') FROM groups g WHERE g.restricted
            AND NOT EXISTS (SELECT FROM group_members m WHERE m.group_id = g.id AND m.user_id = p_user)), '') || ',' END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_hidden_groups_of(uuid, text[]) FROM PUBLIC;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_hidden_groups_of(p_user uuid) RETURNS text
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT app_hidden_groups_of(p_user, app_permissions_of(p_user))
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_begin_key(p_user uuid, p_scopes text[]) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
DECLARE
    perms text[] := app_permissions_of(p_user);
BEGIN
    IF p_scopes IS NOT NULL THEN
        perms := app_narrow_permissions(perms, p_scopes);
    END IF;
    PERFORM set_config('app.current_user_id', p_user::text, true);
    PERFORM set_config('app.permissions', ',' || array_to_string(perms, ',') || ',', true);
    PERFORM set_config('app.on_behalf_of', '', true);
    PERFORM set_config('app.hidden_groups', app_hidden_groups_of(p_user, perms), true);
    PERFORM set_config('app.saving', ',', true);
    -- The person's groups that have any record shared with them: almost always none, and then the read policy never
    -- looks at shares (app_sees_task).
    PERFORM set_config('app.share_groups', ',' || coalesce((SELECT string_agg(m.group_id::text, ',')
        FROM group_members m WHERE m.user_id = p_user AND EXISTS (SELECT 1 FROM task_shares s WHERE s.group_id = m.group_id)), '') || ',', true);
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_begin(p_user uuid) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    PERFORM app_begin_key(p_user, NULL);
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_query_identity(OUT user_id uuid, OUT perms text, OUT hidden text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public
    AS $$
DECLARE
    parts text[] := string_to_array(current_setting('query.token', true), '|');
    p text[];
BEGIN
    IF coalesce(array_length(parts, 1), 0) <> 4
       OR encode(hmac(convert_to(parts[1] || '|' || parts[2] || '|' || parts[3], 'UTF8'), (SELECT key FROM query_keys), 'sha256'), 'hex') <> parts[4] THEN
        RAISE EXCEPTION 'this query carries no valid identity' USING ERRCODE = '42501';
    END IF;
    IF to_timestamp(parts[2]::bigint) < clock_timestamp() THEN
        RAISE EXCEPTION 'this query''s identity has expired' USING ERRCODE = '42501';
    END IF;
    user_id := parts[1]::uuid;
    p := app_permissions_of(user_id);
    IF parts[3] <> '*' THEN
        p := app_narrow_permissions(p, string_to_array(parts[3], ','));
    END IF;
    IF NOT 'query:run' = ANY (p) THEN
        RAISE EXCEPTION 'you may not run queries' USING ERRCODE = '42501';
    END IF;
    perms := ',' || array_to_string(p, ',') || ',';
    hidden := app_hidden_groups_of(user_id, p);
END
$$;
-- +goose StatementEnd

-- app_user_task_share owns the privileged share lookup for both current and named users.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_task_share(p_id uuid) RETURNS text
    LANGUAGE sql STABLE COST 1000
    AS $$ SELECT app_user_task_share(app_current_user_id(), p_id) $$;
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

GRANT EXECUTE ON FUNCTION app_user_sees_task(uuid, text, uuid, uuid, uuid, uuid) TO servicelater_app;

-- Older binaries use the five-argument form for mentions and cannot supply a share.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_user_sees_task(p_user uuid, p_type text, p_requester uuid, p_assignee uuid, p_group uuid)
    RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT app_user_sees_task(p_user, p_type, p_requester, p_assignee, p_group, NULL)
$$;
-- +goose StatementEnd

CREATE OR REPLACE VIEW query.records WITH (security_barrier) AS
    SELECT t.id, tt.prefix || t.number::text AS reference, t.type, t.number, t.title, t.description, t.status,
           t.state_category, t.priority, t.requester_id, t.assignee_id, t.assignment_group_id, t.parent_id, t.fields,
           t.created_at, t.updated_at
    FROM app_query_identity() me
    JOIN tasks t ON app_record_visible(me.user_id, t.requester_id, t.assignee_id, t.assignment_group_id,
        app_record_permission(me.perms, 'read', t.type), me.hidden,
        EXISTS (SELECT FROM task_shares s JOIN group_members m ON m.group_id = s.group_id
                WHERE s.task_id = t.id AND m.user_id = me.user_id))
    JOIN task_types tt ON tt.type = t.type;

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

-- A group lookup needs only its task IDs. The primary key already covers the other
-- direction (one record's groups); replace the narrower group index rather than keeping both.
CREATE INDEX task_shares_group_tasks_idx ON task_shares (group_id) INCLUDE (task_id);
DROP INDEX task_shares_group_idx;

-- +goose Down
CREATE INDEX task_shares_group_idx ON task_shares (group_id);
DROP INDEX task_shares_group_tasks_idx;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_task_share(p_id uuid) RETURNS text
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public COST 1000
    AS $$
    SELECT max(s.access) FROM task_shares s
      JOIN group_members m ON m.group_id = s.group_id AND m.user_id = app_current_user_id()
     WHERE s.task_id = p_id
$$;
-- +goose StatementEnd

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

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_user_sees_task(p_user uuid, p_type text, p_requester uuid, p_assignee uuid, p_group uuid)
    RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT p_user = p_requester
        OR (app_user_can_record(p_user, 'read', p_type)
            AND (p_group IS NULL
                 OR p_assignee = p_user
                 OR NOT EXISTS (SELECT 1 FROM groups g WHERE g.id = p_group AND g.restricted)
                 OR EXISTS (SELECT 1 FROM group_members m WHERE m.group_id = p_group AND m.user_id = p_user)
                 OR app_user_can(p_user, 'restricted:read')));
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_user_sees_task(p_user uuid, p_type text, p_requester uuid, p_assignee uuid, p_group uuid, p_id uuid)
    RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT app_user_sees_task(p_user, p_type, p_requester, p_assignee, p_group)
        OR app_user_task_share(p_user, p_id) IS NOT NULL;
$$;
-- +goose StatementEnd

REVOKE EXECUTE ON FUNCTION app_user_sees_task(uuid, text, uuid, uuid, uuid, uuid) FROM servicelater_app;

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

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_query_identity(OUT user_id uuid, OUT perms text, OUT hidden text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public
    AS $$
DECLARE
    parts text[] := string_to_array(current_setting('query.token', true), '|');
    p text[];
BEGIN
    IF coalesce(array_length(parts, 1), 0) <> 4
       OR encode(hmac(convert_to(parts[1] || '|' || parts[2] || '|' || parts[3], 'UTF8'), (SELECT key FROM query_keys), 'sha256'), 'hex') <> parts[4] THEN
        RAISE EXCEPTION 'this query carries no valid identity' USING ERRCODE = '42501';
    END IF;
    IF to_timestamp(parts[2]::bigint) < clock_timestamp() THEN
        RAISE EXCEPTION 'this query''s identity has expired' USING ERRCODE = '42501';
    END IF;
    user_id := parts[1]::uuid;
    p := app_permissions_of(user_id);
    IF parts[3] <> '*' THEN
        p := app_narrow_permissions(p, string_to_array(parts[3], ','));
    END IF;
    IF NOT 'query:run' = ANY (p) THEN
        RAISE EXCEPTION 'you may not run queries' USING ERRCODE = '42501';
    END IF;
    perms := ',' || array_to_string(p, ',') || ',';
    hidden := CASE WHEN 'restricted:read' = ANY (p) THEN ','
                   ELSE ',' || coalesce((SELECT string_agg(g.id::text, ',') FROM groups g
                                          WHERE g.restricted
                                            AND NOT EXISTS (SELECT 1 FROM group_members m
                                                             WHERE m.group_id = g.id AND m.user_id = parts[1]::uuid)), '') || ','
              END;
END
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
    -- The person's groups that have any record shared with them: almost always none, and then the read policy never
    -- looks at shares (app_sees_task).
    PERFORM set_config('app.share_groups', ',' || coalesce((SELECT string_agg(DISTINCT m.group_id::text, ',')
        FROM group_members m WHERE m.user_id = p_user AND EXISTS (SELECT 1 FROM task_shares s WHERE s.group_id = m.group_id)), '') || ',', true);
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_begin_key(p_user uuid, p_scopes text[]) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    PERFORM app_begin(p_user);
    IF p_scopes IS NOT NULL THEN
        PERFORM set_config('app.permissions',
            ',' || array_to_string(app_narrow_permissions(app_permissions_of(p_user), p_scopes), ',') || ',', true);
    END IF;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_hidden_groups_of(p_user uuid) RETURNS text
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT CASE WHEN app_user_can(p_user, 'restricted:read') THEN ','
                ELSE ',' || coalesce(string_agg(g.id::text, ','), '') || ',' END
    FROM groups g
    WHERE g.restricted
      AND NOT EXISTS (SELECT 1 FROM group_members m WHERE m.group_id = g.id AND m.user_id = p_user);
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_user_can_record(p_user uuid, p_verb text, p_type text) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT ('records:' || p_verb || ':' || p_type) = ANY (perms)
        OR (('records:' || p_verb || ':*') = ANY (perms) AND NOT (('!private:' || p_type) = ANY (perms)))
    FROM (SELECT app_permissions_of(p_user) AS perms) x
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_can_record(p_verb text, p_type text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$ SELECT app_can('records:' || p_verb || ':' || p_type)
              OR (app_can('records:' || p_verb || ':*') AND NOT app_can('!private:' || p_type)) $$;
-- +goose StatementEnd

DROP FUNCTION app_shared_task_ids();
DROP FUNCTION app_hidden_groups_of(uuid, text[]);
DROP FUNCTION app_record_visible(uuid, uuid, uuid, uuid, boolean, text, boolean);
DROP FUNCTION app_record_permission(text, text, text);
