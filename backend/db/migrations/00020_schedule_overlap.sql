-- +goose Up
-- Scheduled runs are marked with the due time that started them, so a schedule can leave a time out while its last
-- run is still going (docs/apps-platform.md §7.8, overlap): a sync that runs longer than its interval would otherwise
-- start a second copy that does the same work again. The index finds a workflow's scheduled runs in flight.
ALTER TABLE workflow_executions ADD COLUMN scheduled_for timestamptz;
CREATE INDEX workflow_executions_scheduled_idx ON workflow_executions (app, workflow, record_id)
    WHERE scheduled_for IS NOT NULL AND status IN ('queued', 'running', 'waiting');

-- +goose Down
DROP INDEX workflow_executions_scheduled_idx;
ALTER TABLE workflow_executions DROP COLUMN scheduled_for;
