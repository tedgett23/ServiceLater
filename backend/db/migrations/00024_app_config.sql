-- +goose Up
-- The values of the settings apps declare (app.yaml config) that are not secrets: a ServiceNow instance's host, a
-- page size. An admin sets them under Admin -> Connections; workflows and their scripts read them as config.<key>.
-- Secrets stay in secrets, encrypted, and are never readable this way. No foreign key to apps, as for secrets: the
-- values outlive an uninstall, so a reinstalled app keeps what an admin set.
CREATE TABLE app_config (
    app_name   text NOT NULL,
    key        text NOT NULL,
    value      jsonb NOT NULL,
    updated_by uuid REFERENCES users (id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (app_name, key)
);
ALTER TABLE app_config ENABLE ROW LEVEL SECURITY;
-- Settings are the admins' (settings:manage), as Admin -> Connections is; the registry reads them as the system.
CREATE POLICY app_config_select ON app_config FOR SELECT TO servicelater_app USING (app_can('settings:manage'));
CREATE POLICY app_config_insert ON app_config FOR INSERT TO servicelater_app WITH CHECK (app_can('settings:manage'));
CREATE POLICY app_config_update ON app_config FOR UPDATE TO servicelater_app USING (app_can('settings:manage'));
CREATE POLICY app_config_delete ON app_config FOR DELETE TO servicelater_app USING (app_can('settings:manage'));

-- +goose Down
DROP TABLE app_config;
