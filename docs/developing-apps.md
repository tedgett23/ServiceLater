# Developing apps

This guide covers the working loop for building your own app: how to lay it out, check it, install it while you
work on it, package it, and promote it to test and production. For what each kind of definition can say (rules,
workflows, forms, SLAs and the rest), see the [app platform design](apps-platform.md). For changing a bundled app
rather than writing your own, see [Bundled apps and local overrides](../apps/README.md).

## Commands at a glance

Every command is a subcommand of the `servicelater` binary. In the Docker stack, run them inside the app
container, for example `docker compose exec app /servicelater app list`. In a development checkout, run
`go run ./cmd/servicelater app ...` from `backend/`, or `backend/bin/servicelater app ...` after `make build`.

| Command | What it does | Needs |
| --- | --- | --- |
| `app validate <path>...` | Checks apps (folders or `.zip` files) without installing them | Nothing |
| `app pack [-o dir] <folder>` | Writes `<name>-<version>.zip` from the shipped layer | Nothing |
| `app dev -url <instance> <folder>` | Installs the folder, then again on every save | A development instance and an API key |
| `app install [-dry-run] [-approve-permissions] [-url instance] <path>...` | Installs or updates apps | The database, or `-url` and an API key |
| `app uninstall <name>...` | Removes apps and their definitions; records are kept | The database |
| `app list` | Shows installed apps, their versions and which layers they came from | The database |
| `app sync [-dry-run]` | Installs or upgrades the bundled apps, with local overrides, as at startup | The database |
| `app export-local [-app name] <dir>` | Writes the changes made in the UI as `local/` files | The database |
| `app import-local [-app name] [-replace] [-dry-run] <dir>` | Loads such files into another instance | The database |

Flags go before paths. Commands that need the database read it from `SL_DATABASE_URL`. Commands that go through an
instance's API (`-url`) read the key from `SL_API_KEY`.

## 1. Lay out the app

An app is a folder with a manifest and a `default/` folder of definitions:

```
my-app/
  app.yaml
  default/
    lifecycles/      one lifecycle per record type
    rules/           before, after and async rules
    workflows/       workflows (and the scripts they load from scripts/)
    scripts/         Starlark files: scripts/<name>.star
    forms/           a record type's form (one per type across all apps)
    fields/          fields added to another app's record type (fields/<type>.yaml)
    notifications/   notification templates
    roles/           roles the app ships
    slas/            SLA definitions
    types/           record types the app defines
    catalog/         service catalog items
    classes/         CMDB classes
    relationships/   CMDB relationship types
  local/             optional: your own overrides of default/, never packed
```

Only the folders you need have to exist. Definitions at the top level, and folders not listed above, are refused.

A minimal manifest:

```yaml
apiVersion: 1
name: my-app                        # lowercase, dashes; also the prefix of fields it adds (my_app_...)
version: 0.1.0                      # bump it for every release you install outside development
author: Example Corp
description: "What the app does, in one sentence."
ServiceLater_min_version: 0.6.0
dependencies:
  - core-itsm: ">=0.1.0"
  - incident-management: ">=0.5.0"
permissions:                        # what the app's own runs (async rules, workflows) may do
  - records:read:incident
  - records:update:incident
  - http:api.example.com            # hosts an http.request step may call
config:                             # filled in by an admin under Admin → Connections
  - key: api_token
    label: Example API token
    type: secret                    # only ever sent by http.request steps (secret: api_token)
  - key: instance                   # read by workflows and their scripts as config.instance
    label: Which instance to call, such as acme.example.com
    type: string                    # string, bool or int
    default: dev.example.com        # optional; what is read until an admin sets it
```

Quote any `description` or `label` that contains a colon. The [app platform design §4.1](apps-platform.md#41-manifest)
lists every manifest key, and the [bundled apps](../apps/) are complete examples. To add fields to another app's
record type, see [Add fields from your own app](../apps/README.md#add-fields-from-your-own-app).

## 2. Validate as you go

```sh
servicelater app validate ./my-app
```

Validation needs no database. It reads the manifest, merges `local/` over `default/` if both exist, type-checks
every expression and script, and checks every workflow graph. All problems are listed at once, each naming its
file. Run it in CI on every commit.

Some checks can only happen at install, because they depend on what else is installed:

- dependencies and their versions;
- the fields of another app's form that your rules and workflows use (for example incident-management's
  `category`): a misspelled field or a wrong type is refused at install;
- record types owned by another app.

## 3. Develop against a running instance

`app dev` installs your folder into an instance through its API, then installs it again every time a file in the
folder changes, until you press Ctrl-C:

```sh
export SL_API_KEY=slk_...
servicelater app dev -url http://localhost:8080 -approve-permissions ./my-app
```

A save that does not compile is reported, and the instance keeps the last good version. Each install prints its
plan: definitions added, changed and removed.

It needs three things set up once:

1. **A development instance.** Under Admin → Instance, set the environment to **Development**. The instance refuses
   `app dev` otherwise, so a wrong `-url` never reaches test or production. In development, `app dev` needs no
   version bump and may go back a version.
2. **A service account and key.** Under Admin → Users, add a service account, grant it a role holding
   `apps:manage` (and `roles:manage` if you pass `-approve-permissions`), and create an API key on its page. The key
   is shown once.
3. **Approval of the app's permissions.** An install that adds permissions to the app is refused unless you pass
   `-approve-permissions`.

Options:

| Flag | Default | Meaning |
| --- | --- | --- |
| `-url` | `SL_URL` | The instance's base URL |
| `-approve-permissions` | off | Grant permissions the manifest adds |
| `-interval` | `500ms` | How often to look for changes (polling works in containers and on network folders) |
| `-once` | off | Install once and exit |

Installs show up under Admin → Apps as installed by `<service account> (dev)`. Runs, rule failures and workflow
steps are under Runs and in the workflow builder while you test.

**Without an API:** on a machine with database access, `servicelater app install ./my-app` installs straight into
`SL_DATABASE_URL`. Run it again after each change. This path needs no development instance and no key.

**Local dev server:** with `make dev-db` and `make dev-backend` running (see the [contributor guide](../CONTRIBUTING.md)),
sign in as `admin@localhost`, mark the instance as development, create the service account and key, and use
`-url http://localhost:8080`.

## 4. Package the app

```sh
servicelater app pack -o dist ./my-app
# wrote dist/my-app-0.2.0.zip
```

A `.zip` is a zip of `app.yaml` and `default/`. It never includes `local/`, so your own overrides stay with you.
Packing validates the shipped layer on its own first and fails if it is invalid. The same files always produce the
same archive.

Before packing a release:

1. Bump `version` in `app.yaml`. Instances refuse to install a lower version than the one installed, except from
   the command line without `-url`, which can roll back.
2. Set `ServiceLater_min_version` to the oldest release your app needs.
3. Run `servicelater app validate` on the folder.

## 5. Install on test and production

There are three ways, all doing the same thing: show the plan, then install in one transaction or not at all.

**Admin → Apps** (permission `apps:manage`). Upload the `.zip` to see what installing would do: definitions
added, changed and removed, status renames, the permissions the app asks for, and any problem. Then install it.
Approving new permissions needs `roles:manage` too. The same page removes an app after you type its name.

**A pipeline, through the API:**

```sh
export SL_API_KEY=slk_...   # a service account with apps:manage (and roles:manage to approve permissions)
servicelater app install -url https://servicelater.example.com -dry-run dist/my-app-0.2.0.zip
servicelater app install -url https://servicelater.example.com -approve-permissions dist/my-app-0.2.0.zip
```

`-dry-run` prints the plan and changes nothing. A folder given instead of an app `.zip` is packed first. Apps are sent
in the order given.

**Straight into the database**, from a machine that can reach it:

```sh
servicelater app install -dry-run ./dist/my-app-0.2.0.zip other-app/
servicelater app install ./dist/my-app-0.2.0.zip other-app/
```

Several apps install as one batch, dependencies first: all of them or none.

After installing, an admin fills in the app's `config` under Admin → Connections (secrets are stored encrypted and
never shown again; other settings are read by the app's workflows and workflow scripts as `config.<key>`, so one app
can serve different systems on different instances). Installs take effect at once on every server; roles the app adds apply within 5 seconds.

**Updating** is installing a higher version. Only what changed gets a new version. An update that removes a
lifecycle status records still use is refused unless it says where those records go (`renamed_from` or `migrate:`).
Running workflows finish on the version they started with.

**Removing:** `servicelater app uninstall my-app` (or Admin → Apps) removes the app's definitions, rules and
workflows. Records are kept; record types the app defined are retired, so their records still open by reference. An
uninstall that would break another installed app (one that uses a field your app's form provides) is refused,
naming that app.

## 6. Changes made in the UI and local overrides

Admins can change installed apps without touching your files: the workflow builder, the rule, form, catalog and
script editors all save into the instance's **studio layer**, kept in the database and applied over every install
and upgrade of the app. Your upgrades replace `default/` and leave those changes alone, merged key by key over your
new version (see [Layers](apps-platform.md#45-layers-default-and-local)).

To move such changes from one instance to another, as files in version control:

```sh
# on dev
servicelater app export-local -app my-app ./my-app-local
# on test or production
servicelater app import-local -app my-app -dry-run ./my-app-local
servicelater app import-local -app my-app ./my-app-local
```

Without `-app`, `export-local` writes one folder per app. `-replace` on import also removes changes the files do
not have, so the instance matches them exactly. The same folder can instead be mounted as `SL_APPS_LOCAL_DIR`.

## 7. Bundled apps

The first-party apps in [`apps/`](../apps/) are embedded in the binary and installed at every start (choose which
with `SL_BUNDLED_APPS`: `all`, `none` or a comma list). They cannot be uploaded or removed from Admin → Apps; they
change when ServiceLater is upgraded, or through local overrides.

- `servicelater app sync` reinstalls them on demand, with the overrides in `SL_APPS_LOCAL_DIR/<app>/` applied. Run it
  after editing an override. In a development checkout, `make sync-apps` does this with `apps-local/`.
- `app uninstall` of a bundled app lasts only until the next start unless you also leave it out of
  `SL_BUNDLED_APPS`.
- `make apps-validate` validates every bundled app; `make pack-apps` packs each of them after `make build`.

## Troubleshooting

| Message or symptom | Cause and fix |
| --- | --- |
| `409 ... development` from `app dev` | The instance is not marked development (Admin → Instance) |
| `401` or `403` from `-url` commands | `SL_API_KEY` is missing, revoked, or its account lacks `apps:manage` (or `roles:manage` for `-approve-permissions`) |
| "needs the ... permission" at install | Add the permission to the manifest's `permissions:` and install with `-approve-permissions` |
| A lower version is refused | Bump `version`, or roll back from the command line without `-url` |
| "undefined field" only at install | Your rule or workflow uses a field of another app's form that is not installed or is spelled differently |
| `... is not supported yet` | The folder (`knowledge/`, `ui/`) is reserved for later; remove it |
| A bundled app came back after uninstalling | Leave it out of `SL_BUNDLED_APPS` |
