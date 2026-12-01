-- +goose Up
-- What each workflow step saw and did, for the builder's step window and the run viewer (docs/apps-platform.md §7.7):
-- vars_out holds the variables the step changed (a removed one as null), vars_in the whole of the variables on the
-- first step of a pass (the run's first step, and the first after each repeat), so the variables any step started with
-- are that snapshot plus the changes of the steps between. Large values are trimmed (workflowengine/stepdata.go).
-- NULL on rows written before this migration.
ALTER TABLE workflow_steps
    ADD COLUMN vars_in  jsonb,
    ADD COLUMN vars_out jsonb;

-- +goose Down
ALTER TABLE workflow_steps
    DROP COLUMN vars_out,
    DROP COLUMN vars_in;
