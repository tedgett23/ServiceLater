-- +goose Up
-- Organizations, people, their credentials and sessions, the working hours teams keep, the teams (groups) themselves,
-- and the fields apps add to people.

-- Organizations (docs/apps-platform.md §8.8; the user's call 2026-12-03): the core boundary between customers. A
-- person, a group and a record may belong to an organization; none means the provider (your own staff), so an
-- instance with one organization never sees any of this. Someone in an organization sees only their organization's
-- people, groups and memberships, and the provider's staff; the provider's people (and app principals) see
-- everyone. Records keep their own rule (requester and shares): a record's organization says whose it is, and apps
-- (customers) share by it. Apps add fields to organizations (organization_fields, kept in fields).
CREATE TABLE organizations (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text NOT NULL CONSTRAINT organizations_name_length CHECK (length(name) BETWEEN 1 AND 200),
    fields     jsonb NOT NULL DEFAULT '{}'::jsonb
        CONSTRAINT organizations_fields_object CHECK (jsonb_typeof(fields) = 'object' AND pg_column_size(fields) <= 65536),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX organizations_name_key ON organizations (lower(name));

-- +goose StatementBegin
CREATE FUNCTION organizations_touch() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER organizations_touch BEFORE UPDATE ON organizations FOR EACH ROW EXECUTE FUNCTION organizations_touch();

-- The caller's organization, null for the provider's people (app_begin_key sets it per transaction).
-- +goose StatementBegin
CREATE FUNCTION app_current_org() RETURNS uuid
    LANGUAGE sql STABLE
    AS $$ SELECT NULLIF(current_setting('app.organization', true), '')::uuid $$;
-- +goose StatementEnd

-- Whether the caller may see what belongs to an organization (null: the provider's, which everyone sees).
-- +goose StatementBegin
CREATE FUNCTION app_org_visible(p_org uuid) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$ SELECT app_current_org() IS NULL OR p_org IS NULL OR p_org = app_current_org() $$;
-- +goose StatementEnd

ALTER TABLE organizations ENABLE ROW LEVEL SECURITY;
CREATE POLICY organizations_select ON organizations FOR SELECT TO servicelater_app
    USING (app_current_user_id() IS NOT NULL AND (app_current_org() IS NULL OR id = app_current_org()));
CREATE POLICY organizations_insert ON organizations FOR INSERT TO servicelater_app WITH CHECK (app_can('organizations:manage'));
CREATE POLICY organizations_update ON organizations FOR UPDATE TO servicelater_app
    USING (app_can('organizations:manage')) WITH CHECK (app_can('organizations:manage'));
CREATE POLICY organizations_delete ON organizations FOR DELETE TO servicelater_app USING (app_can('organizations:manage'));

CREATE TABLE users (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email               text NOT NULL UNIQUE,
    name                text NOT NULL,
    -- The base role; roles granted on top of it (access) add permissions. Only roles:manage may make or unmake an
    -- admin, and only users:manage may change a role (users_guard).
    role                text NOT NULL DEFAULT 'end_user' CHECK (role IN ('admin', 'agent', 'end_user')),
    -- Who approves what this person requests. Set only by those who manage people: otherwise anyone could name their
    -- own approver.
    manager_id          uuid REFERENCES users (id) ON DELETE SET NULL CHECK (manager_id <> id),
    -- An app's service principal (docs/apps-platform.md §11, D9): a row with app_name set cannot sign in (no
    -- credentials, and login refuses it), never shows in the directory or pickers, and holds exactly the permissions its
    -- manifest declares, approved at install. Async rules and workflows run as it, on behalf of the person who caused
    -- them.
    app_name            text UNIQUE,
    -- Deactivate, don't delete: a deactivated person cannot sign in, loses any staff or admin power at once, and drops
    -- out of pickers and group() approvers, while their name stays on what they did. Deleting is only possible for
    -- someone nothing references.
    deactivated_at      timestamptz,
    -- Whether notifications also reach them by email (their own row; users_update allows it).
    email_notifications boolean NOT NULL DEFAULT true,
    -- How they want the web UI drawn: following their device (auto), or always light or dark. Kept on the user so it
    -- follows them between browsers.
    theme               text NOT NULL DEFAULT 'auto' CONSTRAINT users_theme CHECK (theme IN ('auto', 'light', 'dark')),
    created_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_app_principal_check CHECK (app_name IS NULL OR role = 'end_user'),
    -- The organization (customer) they belong to; null: the provider's own people, who see everyone. No ON DELETE: an
    -- organization anyone belongs to cannot be removed.
    organization_id     uuid REFERENCES organizations (id)
);
CREATE INDEX users_manager_idx ON users (manager_id) WHERE manager_id IS NOT NULL;

-- The directory: anyone signed in reads people (assignee and requester names, pickers, approvers). Nobody else's
-- secrets live here: passwords are in user_credentials.
ALTER TABLE users ENABLE ROW LEVEL SECURITY;
-- The directory: someone in an organization sees its people and the provider's (and themselves).
CREATE POLICY users_select ON users FOR SELECT TO servicelater_app
    USING (app_current_user_id() IS NOT NULL AND (app_org_visible(organization_id) OR id = app_current_user_id()));
CREATE POLICY users_insert ON users FOR INSERT TO servicelater_app WITH CHECK (app_can('users:manage'));
CREATE POLICY users_update ON users FOR UPDATE TO servicelater_app
    USING (id = app_current_user_id() OR app_can('users:manage'))
    WITH CHECK (id = app_current_user_id() OR app_can('users:manage'));
CREATE POLICY users_delete ON users FOR DELETE TO servicelater_app USING (app_can('users:manage'));

-- There is always at least one active admin, or nobody could manage anyone again. The lock serialises admin changes
-- so two admins demoting each other at once cannot both succeed; each statement in plpgsql sees what committed
-- before it took the lock.
-- +goose StatementBegin
CREATE FUNCTION users_keep_an_admin() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF OLD.role <> 'admin' OR OLD.deactivated_at IS NOT NULL THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.role = 'admin' AND NEW.deactivated_at IS NULL THEN
        RETURN NULL;
    END IF;
    PERFORM pg_advisory_xact_lock(hashtext('servicelater.admins'));
    IF NOT EXISTS (SELECT 1 FROM users WHERE role = 'admin' AND deactivated_at IS NULL AND id <> OLD.id) THEN
        RAISE EXCEPTION 'there must be at least one active admin'
            USING ERRCODE = '23514', CONSTRAINT = 'users_last_admin';
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER users_keep_an_admin AFTER UPDATE OR DELETE ON users FOR EACH ROW EXECUTE FUNCTION users_keep_an_admin();

-- Credentials, sessions and rate limits are owner-only: RLS on with no policies and no grants for the app role, so
-- only db.WithSystem touches them. (The directory policy lets anyone signed in read users rows, which is why password
-- hashes are not on users.)
CREATE TABLE user_credentials (
    user_id       uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    password_hash text NOT NULL,
    updated_at    timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE user_credentials ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON user_credentials FROM servicelater_app;

-- Refresh-token sessions. Unlogged: lost on a crash, people simply sign in again. One row per issued refresh token;
-- rotation inserts a new row in the same family.
CREATE UNLOGGED TABLE sessions (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    family_id  uuid NOT NULL,
    token_hash bytea NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    rotated_at timestamptz
);
CREATE INDEX sessions_family_idx ON sessions (family_id);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);
ALTER TABLE sessions ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON sessions FROM servicelater_app;

CREATE UNLOGGED TABLE rate_limits (
    key          text PRIMARY KEY,
    count        integer NOT NULL,
    window_start timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE rate_limits ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON rate_limits FROM servicelater_app;

-- Rate limits (settings limits.*, Admin → Rate limits; internal/ratelimit). Each api server counts API requests in
-- memory, so a request costs no database work, and once a second adds what it counted here and reads back the totals
-- every server has counted: the limit is shared by all of them, give or take a second. Counts are per caller and
-- per minute. Unlogged (lost on a crash, which only forgets a minute's counts); system only; windows older than five
-- minutes are removed by the servers that write them.
CREATE UNLOGGED TABLE rate_counts (
    key          text NOT NULL,
    window_start timestamptz NOT NULL,
    count        int NOT NULL,
    PRIMARY KEY (key, window_start)
);
CREATE INDEX rate_counts_window_idx ON rate_counts (window_start);
ALTER TABLE rate_counts ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON rate_counts FROM servicelater_app;

-- An admin setting someone's password, or cutting off a deactivated person's sessions, goes through these, in the
-- same transaction as the rest of the change. A service account never gets a password.
-- +goose StatementBegin
CREATE FUNCTION app_set_password(p_user_id uuid, p_hash text) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    IF NOT app_can('users:manage') THEN
        RAISE EXCEPTION 'only an admin may set a password' USING ERRCODE = '42501';
    END IF;
    IF p_user_id IS DISTINCT FROM app_current_user_id() AND NOT app_can('roles:manage') AND NOT app_covers_user(p_user_id) THEN
        RAISE EXCEPTION 'changing the password of someone who may do more than you needs roles:manage' USING ERRCODE = '42501';
    END IF;
    IF EXISTS (SELECT 1 FROM service_accounts WHERE user_id = p_user_id) THEN
        RAISE EXCEPTION 'a service account signs in with API keys, not a password' USING ERRCODE = '22023';
    END IF;
    INSERT INTO user_credentials (user_id, password_hash) VALUES (p_user_id, p_hash)
    ON CONFLICT (user_id) DO UPDATE SET password_hash = EXCLUDED.password_hash, updated_at = now();
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_revoke_sessions(p_user_id uuid) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    IF NOT app_can('users:manage') THEN
        RAISE EXCEPTION 'only an admin may sign someone out' USING ERRCODE = '42501';
    END IF;
    DELETE FROM sessions WHERE user_id = p_user_id;
END $$;
-- +goose StatementEnd

-- Business calendars: working hours in a time zone, less holidays, which SLA clocks count and groups keep. Like freeze
-- windows they are reference data people edit at run time (holidays change every year), which an app cannot define a
-- table for yet (docs/apps-platform.md, open question 11), so the table is core. A calendar that is missing when a
-- clock needs it counts every hour, and the problem is logged.
CREATE TABLE business_calendars (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- What an SLA definition writes after calendar: (lowercase letters, digits and hyphens).
    name       text NOT NULL UNIQUE CHECK (name ~ '^[a-z][a-z0-9-]{1,62}$'),
    label      text NOT NULL CHECK (length(btrim(label)) BETWEEN 1 AND 200),
    -- An IANA zone (Europe/London); internal/api checks it, since Postgres has no immutable test for one.
    time_zone  text NOT NULL,
    -- The working week: [{"day": 1, "start": "09:00", "end": "17:00"}, ...], day 0 = Sunday.
    hours      jsonb NOT NULL CHECK (jsonb_typeof(hours) = 'array' AND jsonb_array_length(hours) BETWEEN 1 AND 70),
    holidays   date[] NOT NULL DEFAULT '{}' CHECK (cardinality(holidays) <= 1000),
    created_by uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Everyone signed in reads them (a save as anyone, even an end user filing an incident, starts a clock that needs its
-- calendar); calendars:manage writes them.
ALTER TABLE business_calendars ENABLE ROW LEVEL SECURITY;
CREATE POLICY business_calendars_select ON business_calendars FOR SELECT TO servicelater_app USING (app_current_user_id() IS NOT NULL);
CREATE POLICY business_calendars_insert ON business_calendars FOR INSERT TO servicelater_app WITH CHECK (app_can('calendars:manage'));
CREATE POLICY business_calendars_update ON business_calendars FOR UPDATE TO servicelater_app
    USING (app_can('calendars:manage')) WITH CHECK (app_can('calendars:manage'));
CREATE POLICY business_calendars_delete ON business_calendars FOR DELETE TO servicelater_app USING (app_can('calendars:manage'));

-- The calendars that ship: Business hours (8x5, Monday to Friday 09:00 to 17:00 UTC, which incident-management's
-- SLAs name) and Extended hours (12x5, 07:00 to 19:00). Every hour (24x7) is no calendar at all. Operators change
-- hours, zone and holidays to match their own; this never overwrites them. Tests call it again after wiping users,
-- which takes the calendars with them.
-- +goose StatementBegin
CREATE FUNCTION app_seed_business_calendars() RETURNS void
    LANGUAGE sql
    AS $$
    INSERT INTO business_calendars (name, label, time_zone, hours) VALUES
        ('business-hours', 'Business hours', 'UTC',
         '[{"day":1,"start":"09:00","end":"17:00"},{"day":2,"start":"09:00","end":"17:00"},{"day":3,"start":"09:00","end":"17:00"},
           {"day":4,"start":"09:00","end":"17:00"},{"day":5,"start":"09:00","end":"17:00"}]'),
        ('extended-hours', 'Extended hours', 'UTC',
         '[{"day":1,"start":"07:00","end":"19:00"},{"day":2,"start":"07:00","end":"19:00"},{"day":3,"start":"07:00","end":"19:00"},
           {"day":4,"start":"07:00","end":"19:00"},{"day":5,"start":"07:00","end":"19:00"}]')
    ON CONFLICT (name) DO NOTHING;
$$;
-- +goose StatementEnd
SELECT app_seed_business_calendars();

-- Groups are teams of people: who a record is routed to (its assignment group) and who a workflow asks (group() in an
-- approval's approvers). Membership is open to anyone, not just staff, because an approver need not be an agent.
CREATE TABLE groups (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 100),
    description text NOT NULL DEFAULT '' CHECK (length(description) <= 1000),
    -- A restricted group (HR, Security) keeps the records routed to it to its members: other staff who may read the
    -- record type do not see them. The requester always sees their own, the assignee what is assigned to them, and
    -- anyone holding restricted:read sees past it. Restricting or lifting needs roles:manage (groups_guard_restricted).
    restricted  boolean NOT NULL DEFAULT false,
    -- The group's own working hours: what an SLA counting "the assignment group's calendar" uses. A calendar a group
    -- works by cannot be deleted.
    calendar_id uuid REFERENCES business_calendars (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    -- The organization (customer) it belongs to; null: the provider's.
    organization_id uuid REFERENCES organizations (id)
);
-- Expressions name a group (group('CAB')), so a name is unique whatever its case.
CREATE UNIQUE INDEX groups_name_key ON groups (lower(name));

CREATE TABLE group_members (
    group_id uuid NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    user_id  uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    added_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_id, user_id)
);
CREATE INDEX group_members_user_idx ON group_members (user_id);

-- Like the directory, everyone signed in may read groups and who is in them: a workflow runs as the person who started
-- it, who may be an end user, and its group() must still resolve. groups:manage changes them. Changing the members of
-- a group that holds a role, or of a restricted group, also needs roles:manage: otherwise managing groups would be a
-- way to hand out roles or a view of restricted records.
ALTER TABLE groups ENABLE ROW LEVEL SECURITY;
CREATE POLICY groups_select ON groups FOR SELECT TO servicelater_app
    USING (app_current_user_id() IS NOT NULL AND app_org_visible(organization_id));
CREATE POLICY groups_insert ON groups FOR INSERT TO servicelater_app WITH CHECK (app_can('groups:manage'));
CREATE POLICY groups_update ON groups FOR UPDATE TO servicelater_app USING (app_can('groups:manage')) WITH CHECK (app_can('groups:manage'));
CREATE POLICY groups_delete ON groups FOR DELETE TO servicelater_app USING (app_can('groups:manage'));

ALTER TABLE group_members ENABLE ROW LEVEL SECURITY;
CREATE POLICY group_members_select ON group_members FOR SELECT TO servicelater_app
    USING (app_current_user_id() IS NOT NULL AND (app_current_org() IS NULL
        OR (app_org_visible((SELECT g.organization_id FROM groups g WHERE g.id = group_id))
            AND app_org_visible((SELECT u.organization_id FROM users u WHERE u.id = user_id)))));

-- +goose StatementBegin
CREATE FUNCTION groups_touch() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    NEW.updated_at = now();
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER groups_touch BEFORE UPDATE ON groups FOR EACH ROW EXECUTE FUNCTION groups_touch();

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

CREATE INDEX users_organization_idx ON users (organization_id) WHERE organization_id IS NOT NULL;
CREATE INDEX groups_organization_idx ON groups (organization_id) WHERE organization_id IS NOT NULL;

-- +goose Down
DROP TABLE person_fields;
DROP FUNCTION person_fields_touch();
DROP TABLE group_members;
DROP TABLE groups;
DROP FUNCTION groups_touch();
DROP TABLE business_calendars;
DROP FUNCTION app_seed_business_calendars();
DROP FUNCTION app_revoke_sessions(uuid);
DROP FUNCTION app_set_password(uuid, text);
DROP TABLE rate_counts;
DROP TABLE rate_limits;
DROP TABLE sessions;
DROP TABLE user_credentials;
DROP TABLE users;
DROP TABLE organizations;
DROP FUNCTION organizations_touch();
DROP FUNCTION app_org_visible(uuid);
DROP FUNCTION app_current_org();
DROP FUNCTION users_keep_an_admin();
