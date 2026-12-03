-- +goose Up
ALTER TABLE sso_providers ADD COLUMN auto_link_privileged boolean NOT NULL DEFAULT false;

-- Subjects only identify an account within the issuer and client that issued them.
-- Keep provider IDs with existing links tied to that identity namespace.
-- +goose StatementBegin
CREATE FUNCTION sso_guard_identity_namespace() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    IF (OLD.issuer, OLD.client_id) IS DISTINCT FROM (NEW.issuer, NEW.client_id)
       AND EXISTS (SELECT FROM user_identities WHERE provider_id = OLD.id) THEN
        RAISE EXCEPTION 'create a new provider to change the issuer or client ID of a provider with linked accounts'
            USING ERRCODE = '22023';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER sso_guard_identity_namespace BEFORE UPDATE ON sso_providers
    FOR EACH ROW EXECUTE FUNCTION sso_guard_identity_namespace();

-- +goose Down
DROP TRIGGER sso_guard_identity_namespace ON sso_providers;
DROP FUNCTION sso_guard_identity_namespace();
ALTER TABLE sso_providers DROP COLUMN auto_link_privileged;
