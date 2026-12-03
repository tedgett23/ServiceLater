-- +goose Up
-- Passwords and sign-in addresses can grant control of another account. Require
-- authority over roles in addition to the existing user management permission.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_set_password(p_user_id uuid, p_hash text) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    IF NOT app_can('users:manage') THEN
        RAISE EXCEPTION 'only an admin may set a password' USING ERRCODE = '42501';
    END IF;
    IF p_user_id IS DISTINCT FROM app_current_user_id() AND NOT app_can('roles:manage') THEN
        RAISE EXCEPTION 'changing another person''s password needs roles:manage' USING ERRCODE = '42501';
    END IF;
    IF EXISTS (SELECT 1 FROM service_accounts WHERE user_id = p_user_id) THEN
        RAISE EXCEPTION 'a service account signs in with API keys, not a password' USING ERRCODE = '22023';
    END IF;
    INSERT INTO user_credentials (user_id, password_hash) VALUES (p_user_id, p_hash)
    ON CONFLICT (user_id) DO UPDATE SET password_hash = EXCLUDED.password_hash, updated_at = now();
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION users_guard() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF current_user = 'servicelater_app' THEN
        IF NEW.email IS DISTINCT FROM OLD.email
           AND OLD.id IS DISTINCT FROM app_current_user_id()
           AND NOT app_can('roles:manage') THEN
            RAISE EXCEPTION 'changing another person''s email needs roles:manage' USING ERRCODE = '42501';
        END IF;
        IF NOT app_can('users:manage')
           AND (NEW.role IS DISTINCT FROM OLD.role OR NEW.deactivated_at IS DISTINCT FROM OLD.deactivated_at) THEN
            RAISE EXCEPTION 'only an admin may change a role or deactivate someone' USING ERRCODE = '42501';
        END IF;
        IF NOT app_can('users:manage') AND NEW.manager_id IS DISTINCT FROM OLD.manager_id THEN
            RAISE EXCEPTION 'only those who manage people may set someone''s manager' USING ERRCODE = '42501';
        END IF;
        IF NEW.role IS DISTINCT FROM OLD.role AND 'admin' IN (NEW.role, OLD.role) AND NOT app_can('roles:manage') THEN
            RAISE EXCEPTION 'making someone an admin, or taking it away, needs roles:manage' USING ERRCODE = '42501';
        END IF;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION users_guard() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF current_user = 'servicelater_app' THEN
        IF NOT app_can('users:manage')
           AND (NEW.role IS DISTINCT FROM OLD.role OR NEW.deactivated_at IS DISTINCT FROM OLD.deactivated_at) THEN
            RAISE EXCEPTION 'only an admin may change a role or deactivate someone' USING ERRCODE = '42501';
        END IF;
        IF NOT app_can('users:manage') AND NEW.manager_id IS DISTINCT FROM OLD.manager_id THEN
            RAISE EXCEPTION 'only those who manage people may set someone''s manager' USING ERRCODE = '42501';
        END IF;
        IF NEW.role IS DISTINCT FROM OLD.role AND 'admin' IN (NEW.role, OLD.role) AND NOT app_can('roles:manage') THEN
            RAISE EXCEPTION 'making someone an admin, or taking it away, needs roles:manage' USING ERRCODE = '42501';
        END IF;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_set_password(p_user_id uuid, p_hash text) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    IF NOT app_can('users:manage') THEN
        RAISE EXCEPTION 'only an admin may set a password' USING ERRCODE = '42501';
    END IF;
    IF EXISTS (SELECT 1 FROM service_accounts WHERE user_id = p_user_id) THEN
        RAISE EXCEPTION 'a service account signs in with API keys, not a password' USING ERRCODE = '22023';
    END IF;
    INSERT INTO user_credentials (user_id, password_hash) VALUES (p_user_id, p_hash)
    ON CONFLICT (user_id) DO UPDATE SET password_hash = EXCLUDED.password_hash, updated_at = now();
END $$;
-- +goose StatementEnd
