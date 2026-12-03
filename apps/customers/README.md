# Customers

For a service desk that supports several customers (an MSP, or an internal desk with outside customers), on the
platform's organizations (Admin → Organizations). First-party, not installed by default: install it from
Admin → Apps → Available from ServiceLater.

The platform already keeps customers apart: people and groups belong to an organization, someone in one sees only its
people and groups and your own staff, and a record takes its requester's organization. This app adds who at a customer
sees and works its records:

- **Each organization** gets a Customer section (on its page under Admin → Organizations): the email domains its people
  use, and two groups:
  - **Managers**: its members can read every record of the organization (see them, comment publicly).
  - **IT team**: its members can work its records (edit, move, be assigned), as an agent would, for those records only.
  Both are ordinary groups (Admin → Groups), best put in the same organization.
- **Incidents and requests** are shared with their organization's groups as they are filed; moving a record to another
  organization moves the sharing to the new one's groups.
- Customers who are in neither group see only their own records, as any end user does. Agents see every organization's.

Changing an organization's groups applies to records filed or moved to it from then on. To bring its existing records in
line, run the workflow **share-organization-records** (Workflows → customers, Run, with `{"organization": "Acme"}`);
run it too after an import that filed records quietly (servicenow-sync's quiet imports run no rules). Taking a group
away from an organization does not take back what it was shared: delete the group, or unshare those records by hand.

What it builds on: organizations and their fields (docs/apps-platform.md §8.8), reference fields (§8.1) and sharing
records with groups (§9.9).
