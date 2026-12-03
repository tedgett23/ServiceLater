-- +goose Up
-- Changing a provider or its mappings changes which identities and roles it can assert.
CREATE POLICY sso_providers_insert_roles_manage ON sso_providers AS RESTRICTIVE FOR INSERT TO servicelater_app
    WITH CHECK (app_can('roles:manage'));
CREATE POLICY sso_providers_update_roles_manage ON sso_providers AS RESTRICTIVE FOR UPDATE TO servicelater_app
    USING (app_can('roles:manage')) WITH CHECK (app_can('roles:manage'));
CREATE POLICY sso_providers_delete_roles_manage ON sso_providers AS RESTRICTIVE FOR DELETE TO servicelater_app
    USING (app_can('roles:manage'));
CREATE POLICY sso_group_maps_insert_roles_manage ON sso_group_maps AS RESTRICTIVE FOR INSERT TO servicelater_app
    WITH CHECK (app_can('roles:manage'));
CREATE POLICY sso_group_maps_update_roles_manage ON sso_group_maps AS RESTRICTIVE FOR UPDATE TO servicelater_app
    USING (app_can('roles:manage')) WITH CHECK (app_can('roles:manage'));
CREATE POLICY sso_group_maps_delete_roles_manage ON sso_group_maps AS RESTRICTIVE FOR DELETE TO servicelater_app
    USING (app_can('roles:manage'));

-- +goose Down
DROP POLICY sso_group_maps_delete_roles_manage ON sso_group_maps;
DROP POLICY sso_group_maps_update_roles_manage ON sso_group_maps;
DROP POLICY sso_group_maps_insert_roles_manage ON sso_group_maps;
DROP POLICY sso_providers_delete_roles_manage ON sso_providers;
DROP POLICY sso_providers_update_roles_manage ON sso_providers;
DROP POLICY sso_providers_insert_roles_manage ON sso_providers;
