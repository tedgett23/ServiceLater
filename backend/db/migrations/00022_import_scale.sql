-- +goose Up
-- What a large import showed (2026-12-01, servicenow-sync bringing in 50,000 incidents):
-- 1. A foreach parent could sleep for ever: its last child finished while the parent's step was counting children.
-- 2. Finding records by a form field's value (an import matching ServiceNow numbers: query steps, lookups, count()) used
-- the GIN index on tasks.fields as the table's owner, but not as the app: row-level security checks every row of the
-- type before the field, so each lookup read every record of the type (seconds per page at a million incidents).
-- eq and in now find the candidates through the index in app_task_ids_matching, which keeps only what the caller may
-- see (app_sees_task, the read policy itself), and the query reads just those rows.

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION workflow_executions_family() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    IF NEW.status IN ('done', 'failed', 'cancelled') AND OLD.status NOT IN ('done', 'failed', 'cancelled') THEN
        IF NEW.parent_id IS NOT NULL THEN
            -- Lock the parent first. Its step may be counting its children right now, before this commit is visible:
            -- holding its row makes the step wait for this one, or this wait for the step, so the parent either
            -- sees this child finished or is waiting when it is woken here. (Waking only a waiting parent lost the
            -- wake-up when the last child finished during the parent's step: it then slept for ever.)
            PERFORM 1 FROM workflow_executions WHERE id = NEW.parent_id FOR UPDATE;
            UPDATE workflow_executions SET wake_at = now() WHERE id = NEW.parent_id AND status = 'waiting';
        END IF;
        IF NEW.status IN ('failed', 'cancelled') THEN
            UPDATE workflow_executions SET status = 'cancelled', error = 'the run that started it ended', finished_at = now(),
                   updated_at = now()
             WHERE parent_id = NEW.id AND status IN ('queued', 'running', 'waiting');
        END IF;
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_task_ids_matching(p_type text, p_cands jsonb[]) RETURNS SETOF uuid
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public
    AS $$
    SELECT t.id FROM tasks t
    WHERE t.type = p_type AND t.fields @> ANY (p_cands)
      AND app_sees_task(t.id, t.type, t.requester_id, t.assignee_id, t.assignment_group_id, true);
$$;
-- +goose StatementEnd

-- The condition for fields.<name> eq/in on records of p_type: the ids app_task_ids_matching finds, for candidates
-- built as app_form_field_condition builds them (text, and a number for text that is one).
-- +goose StatementBegin
CREATE FUNCTION app_form_field_ids(p_type text, p_field text, p_op text, p_i integer) RETURNS text
    LANGUAGE plpgsql IMMUTABLE SET search_path = public
    AS $$
DECLARE
    name  text := substr(p_field, length('fields.') + 1);
    val   text := format('($1 -> %s -> ''value'')', p_i);
    elems text;
BEGIN
    IF p_field NOT LIKE 'fields.%' OR name !~ '^[a-z][a-z0-9_]{0,62}$' THEN
        RAISE EXCEPTION '% is not a form field (fields.<name>, lowercase letters, digits and underscores)', p_field USING ERRCODE = '22023';
    END IF;
    IF p_op NOT IN ('eq', 'in') THEN
        RAISE EXCEPTION 'app_form_field_ids takes eq or in, not %', p_op USING ERRCODE = '22023';
    END IF;
    elems := CASE p_op WHEN 'in' THEN format('jsonb_array_elements_text(%s)', val) ELSE format('(SELECT %s #>> ''{}'')', val) END;
    -- An array, not IN (subquery): the planner then reads those rows by their key instead of every row of the type.
    RETURN format('x.id = ANY (ARRAY(SELECT app_task_ids_matching(%L, ARRAY(SELECT jsonb_build_object(%L, to_jsonb(e)) FROM %s AS v(e)
                   UNION ALL SELECT jsonb_build_object(%L, n) FROM (SELECT app_text_number(e) FROM %s AS v(e)) AS w(n) WHERE n IS NOT NULL))))',
                  p_type, name, elems, name, elems);
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_find_records(p_type text, p_filters jsonb, p_limit integer) RETURNS SETOF uuid
    LANGUAGE plpgsql STABLE SET search_path = public
    AS $$
DECLARE
    fields  jsonb;
    conds   text[] := ARRAY['true'];
    f       jsonb;
    i       int := 0;
    col     text;
    kind    text;
    cast_to text;
    op      text;
BEGIN
    IF p_type = 'task' OR NOT EXISTS (SELECT 1 FROM task_types WHERE type = p_type) THEN
        RAISE EXCEPTION '% is not a record type to find', p_type USING ERRCODE = '22023';
    END IF;
    fields := '{"id": ["x.id", "id"], "status": ["x.status", "text"], "state_category": ["x.state_category", "text"],
                "requester_id": ["x.requester_id", "id"], "assignee_id": ["x.assignee_id", "id"],
                "assignment_group_id": ["x.assignment_group_id", "id"], "parent_id": ["x.parent_id", "id"],
                "created_at": ["x.created_at", "time"], "updated_at": ["x.updated_at", "time"]}';
    IF p_type = 'change' THEN
        fields := fields || '{"change_type": ["c.change_type", "text"], "planned_start": ["c.planned_start", "time"],
                              "planned_end": ["c.planned_end", "time"]}';
    END IF;
    IF jsonb_typeof(p_filters) <> 'array' THEN
        RAISE EXCEPTION 'filters must be an array' USING ERRCODE = '22023';
    END IF;
    FOR f IN SELECT value FROM jsonb_array_elements(p_filters) LOOP
        IF (f ->> 'field') LIKE 'fields.%' THEN
            IF NOT f ->> 'op' = ANY (ARRAY['eq', 'ne', 'lt', 'lte', 'gt', 'gte', 'in']) THEN
                RAISE EXCEPTION '% is not an operator', f ->> 'op' USING ERRCODE = '22023';
            END IF;
            IF f ->> 'op' IN ('eq', 'in') THEN
                conds := conds || app_form_field_ids(p_type, f ->> 'field', f ->> 'op', i);
            ELSE
                conds := conds || app_form_field_condition(f ->> 'field', f ->> 'kind', f ->> 'op', i);
            END IF;
            i := i + 1;
            CONTINUE;
        END IF;
        IF NOT fields ? (f ->> 'field') THEN
            RAISE EXCEPTION '% cannot be filtered by %', p_type, f ->> 'field' USING ERRCODE = '22023';
        END IF;
        col := fields -> (f ->> 'field') ->> 0;
        kind := fields -> (f ->> 'field') ->> 1;
        cast_to := CASE kind WHEN 'time' THEN 'timestamptz' WHEN 'id' THEN 'uuid' ELSE 'text' END;
        op := CASE f ->> 'op' WHEN 'eq' THEN '=' WHEN 'ne' THEN 'IS DISTINCT FROM' WHEN 'lt' THEN '<' WHEN 'lte' THEN '<='
                              WHEN 'gt' THEN '>' WHEN 'gte' THEN '>=' WHEN 'in' THEN 'in' END;
        IF op IS NULL THEN
            RAISE EXCEPTION '% is not an operator', f ->> 'op' USING ERRCODE = '22023';
        ELSIF op = 'in' THEN
            conds := conds || format('%s = ANY (ARRAY(SELECT jsonb_array_elements_text($1 -> %s -> ''value''))::%s[])', col, i, cast_to);
        ELSE
            conds := conds || format('%s %s ($1 -> %s ->> ''value'')::%s', col, op, i, cast_to);
        END IF;
        i := i + 1;
    END LOOP;
    RETURN QUERY EXECUTE format('SELECT x.id FROM tasks x LEFT JOIN changes c ON c.task_id = x.id AND c.type = x.type
                                 WHERE x.type = %L AND %s ORDER BY x.created_at, x.id LIMIT %s',
                                p_type, array_to_string(conds, ' AND '), least(greatest(coalesce(p_limit, 100), 1), 1000))
        USING p_filters;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_lookup_count(p_target text, p_filters jsonb) RETURNS bigint
    LANGUAGE plpgsql STABLE SET search_path = public
    AS $$
DECLARE
    src    text;
    fields jsonb;
    conds  text[] := ARRAY['true'];
    f      jsonb;
    i      int := 0;
    col    text;
    kind   text;
    cast_to text;
    op     text;
    n      bigint;
BEGIN
    IF p_target = 'freeze_window' THEN
        src := 'freeze_windows x';
        fields := '{"starts_at": ["x.starts_at", "time"], "ends_at": ["x.ends_at", "time"], "applies_to": ["x.id", "scope"]}';
    ELSIF p_target <> 'task' AND EXISTS (SELECT 1 FROM task_types WHERE type = p_target) THEN
        src := format('tasks x LEFT JOIN changes c ON c.task_id = x.id AND c.type = x.type WHERE x.type = %L', p_target);
        fields := '{"id": ["x.id", "id"], "status": ["x.status", "text"], "state_category": ["x.state_category", "text"],
                    "requester_id": ["x.requester_id", "id"], "assignee_id": ["x.assignee_id", "id"],
                    "assignment_group_id": ["x.assignment_group_id", "id"]}';
        IF p_target = 'change' THEN
            fields := fields || '{"change_type": ["c.change_type", "text"], "planned_start": ["c.planned_start", "time"],
                                  "planned_end": ["c.planned_end", "time"]}';
        END IF;
    ELSE
        RAISE EXCEPTION 'a lookup cannot count %', p_target USING ERRCODE = '22023';
    END IF;
    IF jsonb_typeof(p_filters) <> 'array' THEN
        RAISE EXCEPTION 'lookup filters must be an array' USING ERRCODE = '22023';
    END IF;
    FOR f IN SELECT value FROM jsonb_array_elements(p_filters) LOOP
        IF (f ->> 'field') LIKE 'fields.%' AND p_target <> 'freeze_window' THEN
            IF NOT f ->> 'op' = ANY (ARRAY['eq', 'ne', 'lt', 'lte', 'gt', 'gte', 'in']) THEN
                RAISE EXCEPTION '% is not a lookup operator', f ->> 'op' USING ERRCODE = '22023';
            END IF;
            IF f ->> 'op' IN ('eq', 'in') THEN
                conds := conds || app_form_field_ids(p_target, f ->> 'field', f ->> 'op', i);
            ELSE
                conds := conds || app_form_field_condition(f ->> 'field', f ->> 'kind', f ->> 'op', i);
            END IF;
            i := i + 1;
            CONTINUE;
        END IF;
        IF NOT fields ? (f ->> 'field') THEN
            RAISE EXCEPTION '% cannot be filtered by %', p_target, f ->> 'field' USING ERRCODE = '22023';
        END IF;
        col := fields -> (f ->> 'field') ->> 0;
        kind := fields -> (f ->> 'field') ->> 1;
        -- A freeze applies to an item when it lists no items (it applies to everything) or lists that one.
        IF kind = 'scope' THEN
            IF f ->> 'op' <> 'in' THEN
                RAISE EXCEPTION '% is filtered with in, a list of item ids', f ->> 'field' USING ERRCODE = '22023';
            END IF;
            conds := conds || format('(NOT EXISTS (SELECT 1 FROM freeze_window_cis s WHERE s.freeze_id = %s) OR EXISTS (SELECT 1 FROM freeze_window_cis s WHERE s.freeze_id = %s AND s.ci_id = ANY (ARRAY(SELECT jsonb_array_elements_text($1 -> %s -> ''value''))::uuid[])))', col, col, i);
            i := i + 1;
            CONTINUE;
        END IF;
        cast_to := CASE kind WHEN 'time' THEN 'timestamptz' WHEN 'id' THEN 'uuid' ELSE 'text' END;
        op := CASE f ->> 'op' WHEN 'eq' THEN '=' WHEN 'ne' THEN 'IS DISTINCT FROM' WHEN 'lt' THEN '<' WHEN 'lte' THEN '<='
                              WHEN 'gt' THEN '>' WHEN 'gte' THEN '>=' WHEN 'in' THEN 'in' END;
        IF op IS NULL THEN
            RAISE EXCEPTION '% is not a lookup operator', f ->> 'op' USING ERRCODE = '22023';
        ELSIF op = 'in' THEN
            conds := conds || format('%s = ANY (ARRAY(SELECT jsonb_array_elements_text($1 -> %s -> ''value''))::%s[])', col, i, cast_to);
        ELSE
            conds := conds || format('%s %s ($1 -> %s ->> ''value'')::%s', col, op, i, cast_to);
        END IF;
        i := i + 1;
    END LOOP;
    EXECUTE format('SELECT count(*) FROM (SELECT 1 FROM %s %s %s LIMIT 1000) found',
                   src, CASE WHEN p_target = 'freeze_window' THEN 'WHERE' ELSE 'AND' END, array_to_string(conds, ' AND '))
        INTO n USING p_filters;
    RETURN n;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION workflow_executions_family() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public
    AS $$
BEGIN
    IF NEW.status IN ('done', 'failed', 'cancelled') AND OLD.status NOT IN ('done', 'failed', 'cancelled') THEN
        IF NEW.parent_id IS NOT NULL THEN
            UPDATE workflow_executions SET wake_at = now() WHERE id = NEW.parent_id AND status = 'waiting';
        END IF;
        IF NEW.status IN ('failed', 'cancelled') THEN
            UPDATE workflow_executions SET status = 'cancelled', error = 'the run that started it ended', finished_at = now(),
                   updated_at = now()
             WHERE parent_id = NEW.id AND status IN ('queued', 'running', 'waiting');
        END IF;
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_find_records(p_type text, p_filters jsonb, p_limit integer) RETURNS SETOF uuid
    LANGUAGE plpgsql STABLE SET search_path = public
    AS $$
DECLARE
    fields  jsonb;
    conds   text[] := ARRAY['true'];
    f       jsonb;
    i       int := 0;
    col     text;
    kind    text;
    cast_to text;
    op      text;
BEGIN
    IF p_type = 'task' OR NOT EXISTS (SELECT 1 FROM task_types WHERE type = p_type) THEN
        RAISE EXCEPTION '% is not a record type to find', p_type USING ERRCODE = '22023';
    END IF;
    fields := '{"id": ["x.id", "id"], "status": ["x.status", "text"], "state_category": ["x.state_category", "text"],
                "requester_id": ["x.requester_id", "id"], "assignee_id": ["x.assignee_id", "id"],
                "assignment_group_id": ["x.assignment_group_id", "id"], "parent_id": ["x.parent_id", "id"],
                "created_at": ["x.created_at", "time"], "updated_at": ["x.updated_at", "time"]}';
    IF p_type = 'change' THEN
        fields := fields || '{"change_type": ["c.change_type", "text"], "planned_start": ["c.planned_start", "time"],
                              "planned_end": ["c.planned_end", "time"]}';
    END IF;
    IF jsonb_typeof(p_filters) <> 'array' THEN
        RAISE EXCEPTION 'filters must be an array' USING ERRCODE = '22023';
    END IF;
    FOR f IN SELECT value FROM jsonb_array_elements(p_filters) LOOP
        IF (f ->> 'field') LIKE 'fields.%' THEN
            IF NOT f ->> 'op' = ANY (ARRAY['eq', 'ne', 'lt', 'lte', 'gt', 'gte', 'in']) THEN
                RAISE EXCEPTION '% is not an operator', f ->> 'op' USING ERRCODE = '22023';
            END IF;
            conds := conds || app_form_field_condition(f ->> 'field', f ->> 'kind', f ->> 'op', i);
            i := i + 1;
            CONTINUE;
        END IF;
        IF NOT fields ? (f ->> 'field') THEN
            RAISE EXCEPTION '% cannot be filtered by %', p_type, f ->> 'field' USING ERRCODE = '22023';
        END IF;
        col := fields -> (f ->> 'field') ->> 0;
        kind := fields -> (f ->> 'field') ->> 1;
        cast_to := CASE kind WHEN 'time' THEN 'timestamptz' WHEN 'id' THEN 'uuid' ELSE 'text' END;
        op := CASE f ->> 'op' WHEN 'eq' THEN '=' WHEN 'ne' THEN 'IS DISTINCT FROM' WHEN 'lt' THEN '<' WHEN 'lte' THEN '<='
                              WHEN 'gt' THEN '>' WHEN 'gte' THEN '>=' WHEN 'in' THEN 'in' END;
        IF op IS NULL THEN
            RAISE EXCEPTION '% is not an operator', f ->> 'op' USING ERRCODE = '22023';
        ELSIF op = 'in' THEN
            conds := conds || format('%s = ANY (ARRAY(SELECT jsonb_array_elements_text($1 -> %s -> ''value''))::%s[])', col, i, cast_to);
        ELSE
            conds := conds || format('%s %s ($1 -> %s ->> ''value'')::%s', col, op, i, cast_to);
        END IF;
        i := i + 1;
    END LOOP;
    RETURN QUERY EXECUTE format('SELECT x.id FROM tasks x LEFT JOIN changes c ON c.task_id = x.id AND c.type = x.type
                                 WHERE x.type = %L AND %s ORDER BY x.created_at, x.id LIMIT %s',
                                p_type, array_to_string(conds, ' AND '), least(greatest(coalesce(p_limit, 100), 1), 1000))
        USING p_filters;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_lookup_count(p_target text, p_filters jsonb) RETURNS bigint
    LANGUAGE plpgsql STABLE SET search_path = public
    AS $$
DECLARE
    src    text;
    fields jsonb;
    conds  text[] := ARRAY['true'];
    f      jsonb;
    i      int := 0;
    col    text;
    kind   text;
    cast_to text;
    op     text;
    n      bigint;
BEGIN
    IF p_target = 'freeze_window' THEN
        src := 'freeze_windows x';
        fields := '{"starts_at": ["x.starts_at", "time"], "ends_at": ["x.ends_at", "time"], "applies_to": ["x.id", "scope"]}';
    ELSIF p_target <> 'task' AND EXISTS (SELECT 1 FROM task_types WHERE type = p_target) THEN
        src := format('tasks x LEFT JOIN changes c ON c.task_id = x.id AND c.type = x.type WHERE x.type = %L', p_target);
        fields := '{"id": ["x.id", "id"], "status": ["x.status", "text"], "state_category": ["x.state_category", "text"],
                    "requester_id": ["x.requester_id", "id"], "assignee_id": ["x.assignee_id", "id"],
                    "assignment_group_id": ["x.assignment_group_id", "id"]}';
        IF p_target = 'change' THEN
            fields := fields || '{"change_type": ["c.change_type", "text"], "planned_start": ["c.planned_start", "time"],
                                  "planned_end": ["c.planned_end", "time"]}';
        END IF;
    ELSE
        RAISE EXCEPTION 'a lookup cannot count %', p_target USING ERRCODE = '22023';
    END IF;
    IF jsonb_typeof(p_filters) <> 'array' THEN
        RAISE EXCEPTION 'lookup filters must be an array' USING ERRCODE = '22023';
    END IF;
    FOR f IN SELECT value FROM jsonb_array_elements(p_filters) LOOP
        IF (f ->> 'field') LIKE 'fields.%' AND p_target <> 'freeze_window' THEN
            IF NOT f ->> 'op' = ANY (ARRAY['eq', 'ne', 'lt', 'lte', 'gt', 'gte', 'in']) THEN
                RAISE EXCEPTION '% is not a lookup operator', f ->> 'op' USING ERRCODE = '22023';
            END IF;
            conds := conds || app_form_field_condition(f ->> 'field', f ->> 'kind', f ->> 'op', i);
            i := i + 1;
            CONTINUE;
        END IF;
        IF NOT fields ? (f ->> 'field') THEN
            RAISE EXCEPTION '% cannot be filtered by %', p_target, f ->> 'field' USING ERRCODE = '22023';
        END IF;
        col := fields -> (f ->> 'field') ->> 0;
        kind := fields -> (f ->> 'field') ->> 1;
        -- A freeze applies to an item when it lists no items (it applies to everything) or lists that one.
        IF kind = 'scope' THEN
            IF f ->> 'op' <> 'in' THEN
                RAISE EXCEPTION '% is filtered with in, a list of item ids', f ->> 'field' USING ERRCODE = '22023';
            END IF;
            conds := conds || format('(NOT EXISTS (SELECT 1 FROM freeze_window_cis s WHERE s.freeze_id = %s) OR EXISTS (SELECT 1 FROM freeze_window_cis s WHERE s.freeze_id = %s AND s.ci_id = ANY (ARRAY(SELECT jsonb_array_elements_text($1 -> %s -> ''value''))::uuid[])))', col, col, i);
            i := i + 1;
            CONTINUE;
        END IF;
        cast_to := CASE kind WHEN 'time' THEN 'timestamptz' WHEN 'id' THEN 'uuid' ELSE 'text' END;
        op := CASE f ->> 'op' WHEN 'eq' THEN '=' WHEN 'ne' THEN 'IS DISTINCT FROM' WHEN 'lt' THEN '<' WHEN 'lte' THEN '<='
                              WHEN 'gt' THEN '>' WHEN 'gte' THEN '>=' WHEN 'in' THEN 'in' END;
        IF op IS NULL THEN
            RAISE EXCEPTION '% is not a lookup operator', f ->> 'op' USING ERRCODE = '22023';
        ELSIF op = 'in' THEN
            conds := conds || format('%s = ANY (ARRAY(SELECT jsonb_array_elements_text($1 -> %s -> ''value''))::%s[])', col, i, cast_to);
        ELSE
            conds := conds || format('%s %s ($1 -> %s ->> ''value'')::%s', col, op, i, cast_to);
        END IF;
        i := i + 1;
    END LOOP;
    EXECUTE format('SELECT count(*) FROM (SELECT 1 FROM %s %s %s LIMIT 1000) found',
                   src, CASE WHEN p_target = 'freeze_window' THEN 'WHERE' ELSE 'AND' END, array_to_string(conds, ' AND '))
        INTO n USING p_filters;
    RETURN n;
END
$$;
-- +goose StatementEnd

DROP FUNCTION app_form_field_ids(text, text, text, integer);
DROP FUNCTION app_task_ids_matching(text, jsonb[]);
