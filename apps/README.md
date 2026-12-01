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

Use `servicelater app validate <folder>` to check an app without a database or `servicelater app pack <folder>` to package its shipped layer. To write your own app, see [Developing apps](../docs/developing-apps.md). To change which apps install on startup, set `SL_BUNDLED_APPS` in the app service's environment to `all`, `none`, or a comma-separated list of app names.

## Add fields from your own app

An app you write (an import or sync app, say) can add fields to a record type another app owns, such as incidents or requests, without a second app or a local override. Put a `fields/<type>.yaml` file in its `default/` directory.

```yaml
kind: fields
record_type: incident
section: ServiceNow          # the heading the fields appear under, after the form's own sections
fields:
  servicenow_sync_number:
    type: text
    label: ServiceNow number
    read_only_when: has(record.fields.servicenow_sync_number)
    visible_when: user.role != 'end_user'
```

- Every field name starts with the app's name, with dashes as underscores (`servicenow_sync_` for an app named `servicenow-sync`). Field names are at most 40 characters.
- The fields appear on every record of the type. For requests, that includes every catalog item's form. Add `create: true` to also ask for them when filing.
- Added fields cannot be required, and the file has no `validate` checks. `visible_when`, `read_only_when`, `default`, choice `options`, `history`, and `mask` work as they do on a form.
- The app's manifest must hold `records:update:<type>`, for example `records:update:incident`.
- The install refuses a name that the type's form, another app's added fields, or another app's catalog question already uses.
- Uninstalling the app hides the fields. Records keep their values, which return if the fields do.

`visible_when` only hides a field in the interface. Anyone who can read the record can still read its value through the API, search, and SQL queries.

The app's rules, workflows, lifecycles, and SLAs can read and set these fields, and the fields of the form the owning app provides, such as incident-management's `category`. `servicelater app validate` cannot check fields of another app's form, so the install checks them against the forms installed and refuses a misspelled field or a mismatched type. After that, an upgrade, a form editor change, or an uninstall that would remove or retype a field your app uses is refused, naming your app.

See the [incident form example](incident-management/README.md#form) for field and layout overrides, and the [app platform design](../docs/apps-platform.md) for rules, workflows, and permissions.
