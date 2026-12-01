# MCP: ServiceLater for AI agents

ServiceLater includes a [Model Context Protocol](https://modelcontextprotocol.io) server, so AI agents (Claude Code,
Claude Desktop, other MCP clients, your own agents) can work records, search knowledge and edit automation: workflows,
rules and scripts. It is part of the binary and served at **`/mcp`** over the Streamable HTTP transport. It is **off
until an admin turns it on** under Admin → Platform → MCP.

Status: built: service-account keys, the tools, resources and prompts below, and the admin page. OAuth so people
can connect their own clients as themselves is designed here and not built yet; live updates are left out for now.

## 1. Principles

- **MCP is a client of the REST API, never a way around it.** Each tool call becomes one or more requests to
  `/api/v1`, dispatched inside the same server with the caller's own credentials. Authentication, permissions,
  RLS, forms, rules, guards, rate limits, maintenance mode and history apply exactly as they do to the UI.
  A tool can never do something the same key could not do with `curl`.
- **The API is the display source.** Tool results are the API's JSON: references, labels and moves as the server
  formats them. MCP adds no wording of its own.
- **Curated tools, not one per route.** Agents work better with a few dozen well-described tools than with every
  endpoint. The tools mirror tasks people do (find, read, file, update, move, comment, edit a workflow), and the
  OpenAPI document (`/api/v1/openapi.json`, `/docs/api`) stays the reference for everything else.
- **Shown only what the caller may use.** `tools/list` leaves out tools the key lacks the permission for. The REST API
  still decides on every call.
- **Stateless.** The server uses the transport's stateless mode: no `Mcp-Session-Id`, no server-to-client stream.
  Any api server can answer any request, so replicas need no sticky sessions (the "never assume roles are
  co-located" rule). Server-initiated messages (live record changes) are left for later.

## 2. Turning it on

Admin → Platform → MCP (`settings:manage`; `GET|PUT /api/v1/settings/mcp`). Settings (`settings.MCP`, prefix `mcp.`):

| Setting | Default | Meaning |
| --- | --- | --- |
| `mcp.enabled` | off | `/mcp` answers. Off, it is 404, as if it were not there. |
| `mcp.read_only` | off | Only tools that change nothing are offered or run. |
| `mcp.public_comments` | off | Agents may post comments the requester sees. Off, `add_comment` writes internal notes only. |

A clone turns `mcp.enabled` off on the target (it is in the clone safety switch, `settings.Switched`), like outbound
email: a copy of production should not take agent traffic until someone decides it should.

The page also shows the endpoint's address, a Claude Code command to copy, and every tool with the permissions it
needs. A key's last use is on its service account's page (`api_keys.last_used_at`).

## 3. Signing in

### Phase 1: service-account API keys

`Authorization: Bearer slk_…`, the same keys as the REST API (docs/auth.md). `/mcp` accepts **only** the
`Authorization` header, never the session cookie, so a web page cannot drive it through a signed-in browser.

**Getting a key** (needs `users:manage`; admins have it):

1. Admin → People → **Users**, then **Add a service account** at the bottom: a name (the agent's, e.g. "Claude
   triage"), a **Base role** and what it is for. It cannot sign in; it only calls the API with keys.
2. Open the new account from the user list. Give it any extra **Roles** it needs, as you would a person.
3. Under **API keys**, **New key**: a name for where it is used, an optional expiry date, and optionally **Only some
   of what this account can do** to narrow it to chosen permissions. **Make key**.
4. Copy the `slk_…` key at once: it is never shown again (if it is lost, revoke it and make another).
5. Use it as the `Authorization: Bearer` header (§6; Admin → Platform → MCP shows the command with your address).

What an agent may do is what its service account may do, narrowed by the key's scopes:

- **A support agent:** a service account with base role `agent`, maybe narrowed with scopes such as
  `records:read:*`, `records:update:incident`, `comments:internal`.
- **An automation builder:** a service account granted roles holding `workflows:edit`, `rules:edit` and
  `scripts:edit`, or base role `admin` (making one needs `roles:manage`). Nobody can make a key stronger than
  themselves (`app_create_api_key`), so only an admin can hand out a key that edits automation.
- **Read-only:** scope the key to read permissions only, or set `mcp.read_only` for everyone.

What an agent does is recorded as its service account (history, comments, the studio layer's `updated_by`), so it is
always clear which changes came from an agent and from which one.

### Phase 2: OAuth 2.1 (designed, not built)

MCP clients that people use (Claude Desktop, claude.ai connectors, IDEs) sign in with OAuth as the MCP authorization
spec describes, and then act **as that person**, with their own permissions and RLS:

- `/mcp` answers 401 with `WWW-Authenticate: Bearer resource_metadata=…`; `/.well-known/oauth-protected-resource`
  names ServiceLater itself as the authorization server.
- ServiceLater is the authorization server: `/.well-known/oauth-authorization-server`, authorization code + PKCE,
  dynamic client registration (clients are recorded and listed in Admin → MCP, where they can be revoked), a consent
  page in the SPA that reuses the normal sign-in (passwords or SSO), refresh tokens rotated like sessions.
- Tokens are audience-bound to `/mcp` and carry scopes picked on the consent page (read, work records, edit
  automation), mapped to permission scopes with `authz.Narrow`, as API keys are. A token can never do more than its
  person.
- Admins can limit which people may connect clients (a permission, `mcp:connect`), and see and revoke connected
  clients per person.

Until then, people who want an agent to act as themselves use a service account per agent.

## 4. Tools

Every tool's arguments are JSON Schema; records are named by reference (`INC42`), id or incident number, as the API
accepts. Each tool is marked `readOnlyHint` or not, and `destructiveHint` where it undoes work.

**Finding and reading** (any signed-in caller; results as the caller sees them)

| Tool | REST | Needs |
| --- | --- | --- |
| `whoami` | `GET /auth/me` | |
| `search` | `GET /search` | |
| `list_records` | `GET /tickets` | |
| `get_record` | `GET /tickets/{id}` | |
| `list_comments` | `GET /tickets/{id}/comments` | |
| `get_record_history` | `GET /tickets/{id}/history` | |
| `list_record_types` | `GET /record-types` | |
| `get_form` | `GET /forms/{type}` | |
| `get_lifecycle` | `GET /lifecycles/{type}` | |
| `list_groups` | `GET /groups` | |
| `find_people` | `GET /users` | `users:read` |
| `search_knowledge` | `GET /kb/articles` | |
| `get_article` | `GET /kb/articles/{id}` | |
| `list_items` / `get_item` / `item_impact` | `GET /cis…` | `cmdb:read` |
| `my_approvals` | `GET /approvals` | |
| `query_schema` / `run_query` | `GET /query/schema`, `POST /query` | `query:run` |

**Working records** (hidden when `mcp.read_only`)

| Tool | REST | Needs |
| --- | --- | --- |
| `create_record` | `POST /tickets` | as filing in the UI |
| `update_record` | `PATCH /tickets/{id}` | `records:update:<type>` |
| `move_record` | `POST /tickets/{id}/transitions` | `records:update:<type>`; offered moves are in `get_record`'s `moves` |
| `add_comment` | `POST /tickets/{id}/comments` | internal unless `mcp.public_comments` |
| `edit_comment` / `delete_comment` | `PATCH|DELETE /tickets/{id}/comments/{commentId}` | its author / `comments:delete` |
| `delete_record` | `DELETE /tickets/{id}` | `records:delete:<type>`; 409 while records point at it |
| `link_item` / `unlink_item` | `PUT|DELETE /tickets/{id}/cis/{ciId}` | `cmdb:read`, `records:update:<type>` |
| `link_article` / `unlink_article` | `PUT|DELETE /tickets/{id}/articles/{articleId}` | `records:update:<type>` |
| `order_catalog_item` | `POST /catalog/{name}/request` | who the item is available to |
| `create_item` / `update_item` / `delete_item`, `add_relationship` / `remove_relationship` | `/cis…` | `cmdb:manage` |
| `create_article` / `update_article` / `set_article_status` / `delete_article` | `/kb/articles…` | `knowledge:write` (publishing and deleting: `knowledge:publish`) |
| `create_group` / `update_group` / `delete_group`, `add_group_member` / `remove_group_member` | `/groups…` | `groups:manage` |
| `create_freeze_window` / `update_freeze_window` / `delete_freeze_window` | `/freeze-windows…` | `freezes:manage` |
| `save_view` / `delete_view` | `PUT|DELETE /views/{name}` | `query:run` |
| `mark_notification_read` | `POST /notifications/{id}/read` | |

**More reading** (2026-12-01, so an agent can do what the UI does): `query_records` (`POST /tickets/query`, the
structured filter of saved views over records and their form fields), `list_deleted_records`, `record_impact`,
`record_suggestions`, `list_catalog`, `get_cmdb_model`, `item_history`, `list_article_versions`, `list_group_members`,
`get_change_calendar`, `list_freeze_windows`, `list_views` / `get_view` / `read_view` (`QUERY /views/{name}/rows`),
`list_notifications`, `list_permissions`, `list_roles` / `get_role`. A test (`TestEveryMCPToolCallsARealRoute`)
checks each tool against the OpenAPI document, so none can call a route that does not exist.

Deciding approvals is deliberately **not** a tool: an approval is a person's judgement and stays with people.

**Automation** (the builder's API; hidden when `mcp.read_only`, except the reads)

| Tool | REST | Needs |
| --- | --- | --- |
| `list_workflows` / `get_workflow` | `GET /workflows…` | `workflows:read_all` or `workflows:edit` |
| `save_workflow` / `reset_workflow` | `PUT /workflows/{app}/{name}`, `DELETE …/edits` | `workflows:edit` (+ `scripts:edit` for script steps) |
| `list_workflow_runs` / `get_workflow_run` | `GET /workflow-runs…` | `workflows:read_all` |
| `start_workflow` / `cancel_workflow_run` | `POST /workflow-runs`, `POST …/{id}/cancel` | `workflows:run`; a run may have no record, and takes `vars` |
| `get_run_step` / `get_step_last_run` / `workflow_activity` | `GET /workflow-runs/{id}/steps/{seq}`, `GET /workflows/{app}/{name}/steps/{step}/last`, `…/activity` | `workflows:read_all` |
| `save_role` / `reset_role`, `grant_role` / `revoke_role` | `PUT /roles/{name}`, `DELETE …/edits`, `/roles/{name}/grants…` | `roles:manage` |
| `list_rules` / `get_rule` / `get_rule_options` | `GET /rules…`, `GET /rules/{app}` | `workflows:read_all` or `rules:edit` |
| `check_rule` / `save_rule` / `reset_rule` | `POST /rules/{app}/{name}/check`, `PUT`, `DELETE …/edits` | `rules:edit` (+ `scripts:edit` for script actions) |
| `list_script_files` / `get_script_file` | `GET /scripts…` | `workflows:read_all` or `workflows:edit` |
| `check_script` / `test_script` / `save_script_file` / `reset_script_file` | `POST /scripts/check`, `/test`, `PUT|DELETE /scripts/{app}/{file}…` | `scripts:edit` |
| `list_forms` / `get_form_definition` / `check_form` / `save_form` / `reset_form` | `/forms…/definition` | `forms:manage` |
| `list_catalog_items` / `get_catalog_item` / `save_catalog_item` / `reset_catalog_item` | `/catalog-items…` | `catalog:manage` |
| `list_slas` / `set_sla_hours` / `reset_sla_hours` | `/slas…` | `slas:manage` |
| `list_business_calendars` | `GET /business-calendars` | |

Saving goes into the app's **studio layer** like the builder (docs/apps-platform.md §7.7): checked as an install
checks it, every problem listed, nothing changed on a problem, kept across app upgrades, undone with the reset tools.
Never into `default/`.

### Resources

Reference material a client can attach, read as the key like a tool (`internal/api/mcp_extras.go`):

| URI | What |
| --- | --- |
| `servicelater://guides/automation` | How rules, workflows and scripts are written (fixed text in Go; keep it in step with `internal/apps` and `internal/expr`) |
| `servicelater://record-types` | `GET /record-types` |
| `servicelater://lifecycles/{type}` | `GET /lifecycles/{type}` (a template) |
| `servicelater://forms/{type}` | `GET /forms/{type}` (a template) |
| `servicelater://query/schema` | `GET /query/schema`, only for `query:run` |

### Prompts

Ready-made tasks people pick in their client. They only say what to do and ask the agent to show its plan before
changing anything; the tools do the work.

| Prompt | Arguments | Offered to |
| --- | --- | --- |
| `triage_queue` | type, limit | keys that may update some record type |
| `summarize_record` | record | keys that may read some record type |
| `draft_rule` | app, goal, record_type | `rules:edit` |
| `review_workflow` | app, name | `workflows:read_all` or `workflows:edit` |

### Rules

The rule tools use the rule editor's API, which the web UI's Rules pages use too (docs/apps-platform.md §6.8):
`get_rule` gives a rule as YAML, `check_rule` and `save_rule` take the whole rule file, and `get_rule_options` says
what a rule of an app can use. The YAML is a rule file as in an app's `rules/` folder (docs/apps-platform.md §6);
`name` must match the URL, and a new or changed `script` action needs `scripts:edit` too.

## 5. Safety

Ticket text is written by end users, and by anyone who can email the instance when email-to-incident is on. An agent
reading it can meet instructions planted for it (prompt injection). The defences are in layers:

1. **Least privilege.** Give each agent its own service account and narrow its key's scopes. An agent that triages
   needs no `workflows:edit`.
2. **No outbound channel by default.** A public comment notifies the requester (email, SMS), which would let injected
   instructions send data out. `add_comment` writes internal notes until `mcp.public_comments` is turned on.
3. **Read-only switch** for the whole instance (`mcp.read_only`).
4. **Automation edits are reviewable and undoable.** Every save is in the studio layer with who made it; the reset
   tools and Admin → Apps undo it; runs in progress keep the version they started with.
5. **Limits.** Each REST request a tool makes counts against the key's rate limit (Admin → Rate limits, or the key's
   own); the `/mcp` request itself is not counted again.
6. **Origin.** A request with an `Origin` header for another host is refused (DNS rebinding and browser pages), as for
   the REST API.

## 6. Connecting a client

```sh
claude mcp add --transport http servicelater https://servicelater.example.com/mcp \
  --header "Authorization: Bearer slk_…"
```

Any client that speaks Streamable HTTP and can send a header works the same way.

## 7. Implementation notes

- `internal/api/mcp.go`: the handler (`modelcontextprotocol/go-sdk`, `StreamableHTTPOptions{Stateless: true}`), built
  per request with the tools the caller may use. Mounted in `NewRouter` as `POST|GET|DELETE /mcp`, outside `/api/v1`
  so it is not in the OpenAPI document; `server.handler` routes `/mcp` to the API (or proxies it from a web-only
  server).
- `internal/api/mcp_tools.go`: the tool table. Each tool is a method, a path with `{placeholders}` filled from
  arguments, which arguments go to the query string, and the rest as the JSON body. A 2xx answer is the tool's
  result; anything else is a tool error carrying the API's error and `problems`, so the agent can correct itself.
- Dispatch runs the router in process with the caller's `Authorization` header. Read-only tools stop when the client
  goes away (reattached as `stopWithClient` does); changes finish like any other write.
- Tests: `internal/api/mcp_test.go` (an MCP client from the SDK against the router: off is 404, cookie refused, tools
  filtered by permission, read-only setting, internal-only comments, a workflow saved and a rule edited over MCP, RLS
  through MCP, resources and prompts, forms/catalog/SLA tools), `web/e2e/mcp.spec.ts` (the admin page and a key
  connecting), and `deploy/smoke.sh` (off by default, then a tool call).
- The rule tools need the rule editor and `rules:edit` (`00004_access`), described in docs/apps-platform.md §6.8.

## 8. Later

- OAuth 2.1 for people's own clients (§3).
- Live changes (left out 2026-11-29: not needed yet). If revived: a `watch_records` tool that waits up to a minute on
  the realtime hub keeps the server stateless; real `resources/subscribe` needs sessions kept in Postgres.
- A per-call audit log of MCP tool calls, if history and `last_used_at` prove not to be enough.
