-- +goose Up
-- Deleting a record (docs/apps-platform.md §9.8): a hard delete, refused while other records point at it (its tasks,
-- the incidents and changes linked to a problem), with what was deleted kept here. History, comments, links, files and
-- clocks go with the record; this row is what remains: who deleted what, when, and the record as it was.
CREATE TABLE record_deletions (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    task_id      uuid NOT NULL,
    type         text NOT NULL,
    reference    text NOT NULL,
    title        text NOT NULL,
    -- The record's row, with its extension row (incident, change, request) under that name.
    record       jsonb NOT NULL,
    -- No foreign keys: the audit outlives the people in it.
    deleted_by   uuid,
    on_behalf_of uuid,
    deleted_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX record_deletions_at_idx ON record_deletions (deleted_at DESC);
CREATE INDEX record_deletions_type_idx ON record_deletions (type, deleted_at DESC);

-- Read by those who may delete records of the type; written only by the trigger below.
ALTER TABLE record_deletions ENABLE ROW LEVEL SECURITY;
CREATE POLICY record_deletions_select ON record_deletions FOR SELECT TO servicelater_app
    USING (app_can_record('read', type) AND app_can_record('delete', type));
REVOKE INSERT, UPDATE, DELETE ON record_deletions FROM servicelater_app;

-- Before the row goes (its extension row is still there): keep it, stop its runs, and tell those watching. The hint
-- says whether it was routed to a restricted group, because once it is gone the hub cannot look that up.
-- +goose StatementBegin
CREATE FUNCTION tasks_deleted() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
DECLARE
    snapshot jsonb := to_jsonb(OLD);
    restricted boolean := false;
BEGIN
    snapshot := snapshot
        || jsonb_strip_nulls(jsonb_build_object(
            'incident', (SELECT to_jsonb(i) - 'task_id' - 'type' FROM incidents i WHERE i.task_id = OLD.id),
            'change', (SELECT to_jsonb(c) - 'task_id' - 'type' FROM changes c WHERE c.task_id = OLD.id),
            'request', (SELECT to_jsonb(r) - 'task_id' - 'type' FROM requests r WHERE r.task_id = OLD.id)));
    INSERT INTO record_deletions (task_id, type, reference, title, record, deleted_by, on_behalf_of)
    SELECT OLD.id, OLD.type, coalesce(tt.prefix, '') || OLD.number::text, OLD.title, snapshot,
           app_current_user_id(), app_on_behalf_of()
    FROM (SELECT 1) one LEFT JOIN task_types tt ON tt.type = OLD.type;

    UPDATE workflow_executions
    SET status = 'cancelled', finished_at = now(), updated_at = now(), wake_at = NULL, error = 'its record was deleted'
    WHERE record_id = OLD.id AND status IN ('queued', 'running', 'waiting');

    IF OLD.assignment_group_id IS NOT NULL THEN
        SELECT g.restricted INTO restricted FROM groups g WHERE g.id = OLD.assignment_group_id;
    END IF;
    PERFORM pg_notify('ticket_changes', json_build_object(
        'op', 'DELETE', 'id', OLD.id, 'type', OLD.type, 'number', OLD.number, 'status', OLD.status,
        'requester_id', OLD.requester_id, 'assignee_id', OLD.assignee_id, 'restricted', coalesce(restricted, false))::text);
    RETURN OLD;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER tasks_deleted BEFORE DELETE ON tasks FOR EACH ROW EXECUTE FUNCTION tasks_deleted();

-- +goose Down
DROP TRIGGER tasks_deleted ON tasks;
DROP FUNCTION tasks_deleted();
DROP TABLE record_deletions;
