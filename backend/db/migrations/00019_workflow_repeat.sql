-- +goose Up
-- The repeat step (docs/apps-platform.md §7.8): a run that starts again from its first step keeps count of its passes,
-- and of steps_run when the current pass began, so the engine's per-pass step backstop does not stop a long loop.
ALTER TABLE workflow_executions
    ADD COLUMN iteration      integer NOT NULL DEFAULT 0,
    ADD COLUMN iteration_seq  integer NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE workflow_executions
    DROP COLUMN iteration_seq,
    DROP COLUMN iteration;
