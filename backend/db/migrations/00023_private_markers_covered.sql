-- +goose Up
-- A !private:<type> marker only ever takes access away, so whoever makes a key covers it: before this, a service
-- account whose permissions carried a marker the maker's did not (a custom type private to others) could get no key.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_can_cover(p_perm text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT p_perm LIKE '!private:%'
        OR app_can(p_perm)
        OR (p_perm LIKE 'records:%:%' AND app_can('records:' || split_part(p_perm, ':', 2) || ':*')
            AND NOT app_can('!private:' || split_part(p_perm, ':', 3)))
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_can_cover(p_perm text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT app_can(p_perm)
        OR (p_perm LIKE 'records:%:%' AND app_can('records:' || split_part(p_perm, ':', 2) || ':*')
            AND NOT app_can('!private:' || split_part(p_perm, ':', 3)))
$$;
-- +goose StatementEnd
