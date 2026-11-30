-- +goose Up
-- Private custom record types (docs/apps-platform.md §9.6): a custom app's record types are seen through the wildcard
-- records:<verb>:* only by people holding a role its admins chose (admin, until they choose), or by everyone whose role
-- covers every type when they say so; explicit records:<verb>:<type> grants always count. app_permissions_of adds a
-- !private:<type> marker for each type the wildcard does not cover for the person, and every check that reads the
-- wildcard (app_can_record, app_user_can_record, app_can_cover, the query view, and authz.Set.CanRecord in Go) honours
-- it, so the rule is worked out once, per transaction, from the same permissions as before.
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

-- The roles a person holds: their base role and the roles granted to them or their groups (none for an app principal).
-- +goose StatementBegin
CREATE FUNCTION app_roles_of(p_user uuid) RETURNS text[]
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT coalesce(array_agg(DISTINCT r), '{}')
    FROM users u
    JOIN LATERAL (
        SELECT u.role AS r WHERE u.app_name IS NULL
        UNION
        SELECT g.role FROM role_grants g
        WHERE u.app_name IS NULL
          AND (g.user_id = u.id OR g.group_id IN (SELECT m.group_id FROM group_members m WHERE m.user_id = u.id))
    ) x ON true
    WHERE u.id = p_user;
$$;
-- +goose StatementEnd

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

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_can_record(p_verb text, p_type text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$ SELECT app_can('records:' || p_verb || ':' || p_type)
              OR (app_can('records:' || p_verb || ':*') AND NOT app_can('!private:' || p_type)) $$;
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
CREATE OR REPLACE FUNCTION app_narrow_permissions(p_perms text[], p_scopes text[]) RETURNS text[]
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$
    SELECT coalesce(array_agg(DISTINCT x ORDER BY x), '{}')
    FROM (
        SELECT s AS x FROM unnest(p_scopes) s
         WHERE s = ANY (p_perms)
            OR (s LIKE 'records:%:%' AND split_part(s, ':', 3) <> '*'
                AND 'records:' || split_part(s, ':', 2) || ':*' = ANY (p_perms)
                AND NOT ('!private:' || split_part(s, ':', 3)) = ANY (p_perms))
        UNION
        SELECT p FROM unnest(p_scopes) s
          JOIN unnest(p_perms) p ON s LIKE 'records:%:*' AND split_part(s, ':', 3) = '*'
                                AND p LIKE 'records:' || split_part(s, ':', 2) || ':%'
        UNION
        -- What a wildcard does not cover stays not covered, however the key is narrowed.
        SELECT p FROM unnest(p_perms) p WHERE p LIKE '!private:%'
    ) y
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_can_cover(p_perm text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT app_can(p_perm)
        OR (p_perm LIKE 'records:%:%' AND app_can('records:' || split_part(p_perm, ':', 2) || ':*')
            AND NOT app_can('!private:' || split_part(p_perm, ':', 3)))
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
    JOIN task_types tt ON tt.type = t.type;

-- +goose Down
CREATE OR REPLACE VIEW query.records WITH (security_barrier) AS
    SELECT t.id, tt.prefix || t.number::text AS reference, t.type, t.number, t.title, t.description, t.status,
           t.state_category, t.priority, t.requester_id, t.assignee_id, t.assignment_group_id, t.parent_id, t.fields,
           t.created_at, t.updated_at
    FROM app_query_identity() me
    JOIN tasks t ON t.requester_id = me.user_id
        OR ((position(',records:read:' || t.type || ',' IN me.perms) > 0 OR position(',records:read:*,' IN me.perms) > 0)
            AND (t.assignment_group_id IS NULL
                 OR t.assignee_id = me.user_id
                 OR position(',' || t.assignment_group_id::text || ',' IN me.hidden) = 0))
    JOIN task_types tt ON tt.type = t.type;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_can_cover(p_perm text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT app_can(p_perm)
        OR (p_perm LIKE 'records:%:%' AND app_can('records:' || split_part(p_perm, ':', 2) || ':*'))
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_narrow_permissions(p_perms text[], p_scopes text[]) RETURNS text[]
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$
    SELECT coalesce(array_agg(DISTINCT x ORDER BY x), '{}')
    FROM (
        SELECT s AS x FROM unnest(p_scopes) s
         WHERE s = ANY (p_perms)
            OR (s LIKE 'records:%:%' AND split_part(s, ':', 3) <> '*'
                AND 'records:' || split_part(s, ':', 2) || ':*' = ANY (p_perms))
        UNION
        SELECT p FROM unnest(p_scopes) s
          JOIN unnest(p_perms) p ON s LIKE 'records:%:*' AND split_part(s, ':', 3) = '*'
                                AND p LIKE 'records:' || split_part(s, ':', 2) || ':%'
    ) y
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_user_can_record(p_user uuid, p_verb text, p_type text) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT perms && ARRAY['records:' || p_verb || ':' || p_type, 'records:' || p_verb || ':*']
    FROM (SELECT app_permissions_of(p_user) AS perms) x
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_can_record(p_verb text, p_type text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$ SELECT app_can('records:' || p_verb || ':' || p_type) OR app_can('records:' || p_verb || ':*') $$;
-- +goose StatementEnd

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

DROP FUNCTION app_roles_of(uuid);
DROP TABLE app_record_access;
