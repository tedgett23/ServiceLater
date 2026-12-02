-- +goose Up
-- The queue's orders, so a page is read from an index and stops after the page instead of sorting every record
-- (ticketIDQuery in internal/api/ticket_list.go): newest first by type (an app's list), and across types (My work),
-- and by last change for a type. Numbers already have tasks_type_number_key.
CREATE INDEX tasks_type_created_idx ON tasks (type, created_at DESC, id DESC);
CREATE INDEX tasks_created_idx ON tasks (created_at DESC, id DESC);
CREATE INDEX tasks_type_updated_idx ON tasks (type, updated_at DESC, id DESC);

-- +goose Down
DROP INDEX tasks_type_updated_idx;
DROP INDEX tasks_created_idx;
DROP INDEX tasks_type_created_idx;
