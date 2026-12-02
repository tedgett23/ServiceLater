-- +goose Up
-- Reference fields (docs/apps-platform.md §8.1, "Reference fields"): a field of a form, a table or a CMDB class that
-- points at a person, a group or a row of an app's table, holding its id. Two SECURITY DEFINER functions, so a
-- reference works for whoever may see what holds it, not only for those who may read what it points at: whether the
-- one it points at exists (a save refuses a reference to nothing), and the names to show for references a reader has.
-- Names only, by id: nothing is listed, so nothing new is found this way.

-- +goose StatementBegin
CREATE FUNCTION app_reference_exists(p_to text, p_id uuid) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT CASE
        WHEN p_to = 'person' THEN EXISTS (SELECT 1 FROM users u WHERE u.id = p_id AND u.app_name IS NULL AND u.deactivated_at IS NULL)
        WHEN p_to = 'group' THEN EXISTS (SELECT 1 FROM groups g WHERE g.id = p_id)
        WHEN p_to LIKE 'table:%' THEN EXISTS (SELECT 1 FROM app_rows r WHERE r.id = p_id AND r.table_name = substr(p_to, 7))
        ELSE false
    END
$$;
-- +goose StatementEnd

-- The name of each person, group and row given by id (those that no longer exist are left out), and the key a CSV
-- file names it by: a person's email (everyone signed in reads the directory already), a group's or row's name.
-- +goose StatementBegin
CREATE FUNCTION app_reference_labels(p_people uuid[], p_groups uuid[], p_rows uuid[]) RETURNS TABLE (id uuid, label text, key text)
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT u.id, u.name, u.email FROM users u WHERE u.id = ANY(p_people) AND u.app_name IS NULL
    UNION ALL SELECT g.id, g.name, g.name FROM groups g WHERE g.id = ANY(p_groups)
    UNION ALL SELECT r.id, r.display, r.display FROM app_rows r WHERE r.id = ANY(p_rows)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_reference_exists(text, uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION app_reference_labels(uuid[], uuid[], uuid[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_reference_exists(text, uuid) TO servicelater_app;
GRANT EXECUTE ON FUNCTION app_reference_labels(uuid[], uuid[], uuid[]) TO servicelater_app;

-- +goose Down
DROP FUNCTION app_reference_labels(uuid[], uuid[], uuid[]);
DROP FUNCTION app_reference_exists(text, uuid);
