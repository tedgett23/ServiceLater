# ServiceLater documentation

| I want to… | Start here |
| --- | --- |
| Try ServiceLater and file an incident | [Docker quickstart](../README.md#quickstart-with-docker) |
| Set up an instance for my team | [Production setup](install.md) |
| Build an image, split services, or use an existing database | [Deployment reference](deploy.md) |
| Upgrade an instance or protect its data | [Upgrades](deploy.md#upgrading) · [Backups](deploy.md#backups) · [Snapshots and clones](backup-and-clone.md) |
| Set up passwords, API keys, or single sign-on | [Authentication](auth.md) |
| Use the REST API | Open `/docs/api` on your instance for the searchable reference or `/api/v1/openapi.json` for OpenAPI |
| Query records or connect an MCP client | [SQL queries](query.md) · [Model Context Protocol](mcp.md) |
| Customize an incident form or workflow | [Bundled apps and local overrides](../apps/README.md) |
| Build, test, package, and install your own app | [Developing apps](developing-apps.md) |
| Build an app that adds fields to incidents or requests | [Add fields from your own app](../apps/README.md#add-fields-from-your-own-app) |
| Run the development server or tests | [Contributor guide](../CONTRIBUTING.md) |

## Architecture and design

The [app platform design](apps-platform.md) describes manifests, permissions, rules, and workflows. The [worked examples](apps-examples.md) trace incident and change management through the design. For definitions that ship today, browse the [app folders](../apps/).
