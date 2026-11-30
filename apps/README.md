# Bundled apps

ServiceLater installs these seven apps on first start and upgrades them with the server.

| App | What it provides |
| --- | --- |
| [Core ITSM](core-itsm/) | Shared roles, rules, and notifications |
| [Incident management](incident-management/) | Incident forms, lifecycle, and response and resolution targets |
| [Problem management](problem-management/) | Problems and their linked incidents |
| [Change management](change-management/) | Change records, approvals, and workflows |
| [CMDB](cmdb/) | Configuration items and relationships |
| [Knowledge base](knowledge-base/) | Knowledge articles |
| [Service catalog](service-catalog/) | Requestable items and fulfillment workflows |

## Customize an app

Each app has an `app.yaml` manifest and a `default/` directory containing the definitions it ships. The server reads your instance's overrides from `SL_APPS_LOCAL_DIR/<app-name>/`. In the root Docker stack, this is the `apps-local` volume mounted at `/data/apps-local`. Upgrades preserve that volume.

For example, to display the incident state **New** as **Backlog**, create `incident-management/lifecycles/incident.yaml` in the local overrides directory with this content.

```yaml
states:
  new:
    label: Backlog
```

Apply the change with `docker compose exec app /servicelater app sync` or restart the app. In a development checkout, save the file under `apps-local/` and run `make sync-apps`. Mappings merge by key. Lists and scalar values replace the shipped value.

Use `servicelater app validate <folder>` to check an app without a database or `servicelater app pack <folder>` to package its shipped layer. To change which apps install on startup, set `SL_BUNDLED_APPS` in the app service's environment to `all`, `none`, or a comma-separated list of app names.

See the [incident form example](incident-management/README.md#form) for field and layout overrides, and the [app platform design](../docs/apps-platform.md) for rules, workflows, and permissions.
