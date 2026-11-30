-- +goose Up
-- Finding and counting records by their form fields (docs/apps-platform.md §5 and §7.8): a query step's or a
-- schedule's where, a rule's or guard's lookups and a script's count() may name fields.<name>, an extra field the
-- record type's form declares. Install checks the name against the form and the operators against its type
-- (internal/apps/formfilter.go); these functions check the name again and quote it, and compare as the value Go
-- sends says (expr.Filter's kind). RLS is unchanged: both functions run as the caller.
--
-- tasks_fields_path_idx serves equality and in (x.fields @> {name: value}) for every field of every type, so
-- "is this ServiceNow number already here" reads a few index entries, not every incident. Ranges (lt, gt...) on a
-- form field read the records of the type.
CREATE INDEX tasks_fields_path_idx ON tasks USING gin (fields jsonb_path_ops);

-- +goose StatementBegin
-- Text as a number, or null when it is not one ("42" and "-1.5" are; "INC42" is not). A function, so the planner
-- cannot fold a cast of text that is no number into an error before the check that leaves it out.
CREATE FUNCTION app_text_number(p text) RETURNS numeric
    LANGUAGE plpgsql IMMUTABLE SET search_path = public
    AS $$
BEGIN
    IF p ~ '^-?[0-9]{1,30}(\.[0-9]{1,30})?$' THEN
        RETURN p::numeric;
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
-- The condition for one filter on a form field (fields.<name>), against tasks x and the filters in $1: the field's
-- value in x.fields compared with $1 -> p_i -> 'value'. The name is checked here as well as at install, and is only
-- ever quoted into the SQL (%L), never pasted.
--
-- eq, ne and in compare values: text, or a number when the text is one ("42" finds a number field holding 42), as
-- x.fields @> {name: value}, which tasks_fields_path_idx serves. A record without the field is not equal to anything,
-- as a column that is null is. Ranges compare as p_kind says, which Go works out from the value it sends
-- (expr.Filter): number, or time (dates are kept as YYYY-MM-DD, midnight UTC as expressions see them; times as RFC
-- 3339). Comparing times for equality uses the time too, so 2026-01-01T00:00:00Z equals the date 2026-01-01.
CREATE FUNCTION app_form_field_condition(p_field text, p_kind text, p_op text, p_i integer) RETURNS text
    LANGUAGE plpgsql IMMUTABLE SET search_path = public
    AS $$
DECLARE
    name  text := substr(p_field, length('fields.') + 1);
    op    text;
    val   text := format('($1 -> %s -> ''value'')', p_i);
    elems text;
    cands text;
    tim   text;
BEGIN
    IF p_field NOT LIKE 'fields.%' OR name !~ '^[a-z][a-z0-9_]{0,62}$' THEN
        RAISE EXCEPTION '% is not a form field (fields.<name>, lowercase letters, digits and underscores)', p_field USING ERRCODE = '22023';
    END IF;
    IF coalesce(p_kind, 'text') NOT IN ('text', 'number', 'time') THEN
        RAISE EXCEPTION '% is not a kind of form field value', p_kind USING ERRCODE = '22023';
    END IF;
    op := CASE p_op WHEN 'lt' THEN '<' WHEN 'lte' THEN '<=' WHEN 'gt' THEN '>' WHEN 'gte' THEN '>=' END;
    IF p_kind = 'time' AND (op IS NOT NULL OR p_op IN ('eq', 'ne')) THEN
        tim := format('(CASE WHEN (x.fields ->> %L) ~ ''^\d{4}-\d{2}-\d{2}$'' THEN ((x.fields ->> %L) || ''T00:00:00Z'')::timestamptz
                             WHEN (x.fields ->> %L) ~ ''^\d{4}-\d{2}-\d{2}T'' THEN (x.fields ->> %L)::timestamptz END)', name, name, name, name);
        RETURN format('%s %s (%s #>> ''{}'')::timestamptz', tim, coalesce(op, CASE p_op WHEN 'eq' THEN '=' ELSE 'IS DISTINCT FROM' END), val);
    ELSIF p_kind = 'number' AND op IS NOT NULL THEN
        RETURN format('(CASE WHEN jsonb_typeof(x.fields -> %L) = ''number'' THEN (x.fields ->> %L)::numeric END) %s (%s #>> ''{}'')::numeric',
                      name, name, op, val);
    ELSIF p_op IN ('eq', 'ne', 'in') THEN
        elems := CASE p_op WHEN 'in' THEN format('jsonb_array_elements_text(%s)', val) ELSE format('(SELECT %s #>> ''{}'')', val) END;
        cands := format('ARRAY(SELECT jsonb_build_object(%L, to_jsonb(e)) FROM %s AS v(e)
                               UNION ALL SELECT jsonb_build_object(%L, n) FROM (SELECT app_text_number(e) FROM %s AS v(e)) AS w(n) WHERE n IS NOT NULL)',
                        name, elems, name, elems);
        RETURN CASE p_op WHEN 'ne' THEN format('NOT (x.fields @> ANY (%s))', cands) ELSE format('x.fields @> ANY (%s)', cands) END;
    END IF;
    RAISE EXCEPTION '% cannot be compared with % (a % value): ranges take a number or a time', p_field, p_op, coalesce(p_kind, 'text') USING ERRCODE = '22023';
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

-- +goose Down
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

DROP FUNCTION app_form_field_condition(text, text, text, integer);
DROP FUNCTION app_text_number(text);
DROP INDEX tasks_fields_path_idx;
