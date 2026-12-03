# Customers

Customer companies, for a service desk that supports several (an MSP, or an internal desk with outside customers).
First-party, not installed by default: install it from Admin → Apps → Available from ServiceLater.

- **Companies** are a table (`/data/companies`): a name, the email domains its people use, and two groups:
  - **Managers**: its members can read every record of the company (see them, comment publicly).
  - **IT team**: its members can work its records (edit, move, be assigned), as an agent would, for those records only.
  Both are ordinary groups (Admin → Groups); people may be in either or both.
- **People** have a Company (on their page under Admin → Users).
- **Incidents and requests** have a Company. A new one takes its requester's company, and is then shared with that
  company's groups; changing a record's company moves the sharing to the new company's groups.
- Customers who are in neither group see only their own records, as any end user does. Agents see every company's.

Changing a company's groups applies to records filed or re-assigned to it from then on.

What it builds on: tables (docs/apps-platform.md §8.5), reference fields (§8.1), fields on people (§8.6) and sharing
records with groups (§9.9).
