# Sharing a record with its company's groups (docs/apps-platform.md §9.9).

def _groups(company_id):
    """The company's groups as (group id, access) pairs; none when it is gone or unreadable."""
    if not company_id:
        return []
    c = row("companies", company_id)
    if not c:
        return []
    out = []
    if c.fields.get("managers_group"):
        out.append((c.fields["managers_group"], "read"))
    if c.fields.get("it_group"):
        out.append((c.fields["it_group"], "work"))
    return out

def share_with_company(record):
    """Moves the record's sharing from the company it was shared for to the one it belongs to now."""
    now = record.fields.get("customers_company", "")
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
