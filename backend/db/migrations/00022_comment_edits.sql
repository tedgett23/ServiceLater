-- +goose Up
-- Comments can be corrected and removed (docs/apps-platform.md §6.5): its author edits a comment's text, which marks
-- it edited; those holding comments:delete remove one (comments_delete, 00007_records). Nothing else about a comment
-- changes: not who wrote it, its record, nor whether it is internal.
ALTER TABLE task_comments ADD COLUMN edited_at timestamptz;

CREATE POLICY comments_update ON task_comments FOR UPDATE TO servicelater_app
    USING (author_id = app_current_user_id() AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id)
           AND (NOT internal OR app_can('comments:internal')))
    WITH CHECK (author_id = app_current_user_id());

-- +goose StatementBegin
CREATE FUNCTION comments_guard() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.task_id IS DISTINCT FROM OLD.task_id OR NEW.author_id IS DISTINCT FROM OLD.author_id
       OR NEW.on_behalf_of IS DISTINCT FROM OLD.on_behalf_of OR NEW.internal IS DISTINCT FROM OLD.internal
       OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
        RAISE EXCEPTION 'only a comment''s text can be changed' USING ERRCODE = 'check_violation',
            CONSTRAINT = 'task_comments_text_only';
    END IF;
    IF NEW.body IS DISTINCT FROM OLD.body THEN
        NEW.edited_at := now();
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER comments_guard BEFORE UPDATE ON task_comments FOR EACH ROW EXECUTE FUNCTION comments_guard();

-- Those reading the record hear of an edit or a removal as of a new comment: they fetch the comments again.
-- +goose StatementBegin
CREATE FUNCTION comments_notify_change() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
DECLARE
    c task_comments := coalesce(NEW, OLD);
BEGIN
    -- No hint when the record itself is being deleted (its comments go with it): there is nothing left to fetch.
    PERFORM pg_notify('comment_changes', json_build_object(
        'op', TG_OP, 'id', c.id, 'ticket_id', c.task_id, 'internal', c.internal,
        'requester_id', t.requester_id, 'type', t.type)::text)
    FROM tasks t WHERE t.id = c.task_id;
    RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER comments_notify_change AFTER UPDATE OR DELETE ON task_comments
    FOR EACH ROW EXECUTE FUNCTION comments_notify_change();

-- +goose Down
DROP TRIGGER comments_notify_change ON task_comments;
DROP FUNCTION comments_notify_change();
DROP TRIGGER comments_guard ON task_comments;
DROP FUNCTION comments_guard();
DROP POLICY comments_update ON task_comments;
ALTER TABLE task_comments DROP COLUMN edited_at;
