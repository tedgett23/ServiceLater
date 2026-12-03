# Sharing a record with its organization's groups (docs/apps-platform.md §9.9).

def _groups(org_id):
    """The organization's groups as (group id, access) pairs; none when it is gone."""
    if not org_id:
        return []
    o = organization(org_id)
    if not o:
        return []
    out = []
    if o.fields.get("customers_managers_group"):
        out.append((o.fields["customers_managers_group"], "read"))
    if o.fields.get("customers_it_group"):
        out.append((o.fields["customers_it_group"], "work"))
    return out

def share_with_organization(record):
    """Moves the record's sharing from the organization it was shared for to the one it belongs to now."""
    now = record.organization_id or ""
    before = record.fields.get("customers_shared_for", "")
    keep = {}
    for g, access in _groups(now):
        keep[g] = access
    for g, _ in _groups(before):
        if g not in keep:
            share(record, g, access = None)
    for g, access in keep.items():
        share(record, g, access = access)
    update(record, {"fields.customers_shared_for": now})
