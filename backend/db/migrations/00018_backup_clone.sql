-- +goose Up
-- Backups and clones (docs/backup-and-clone.md): snapshots of the whole instance and their restores, clone profiles
-- and the packages made from them, loading a package into another instance, and pulling one on a schedule. The
-- records of what was done (snapshots, restores, packages, loads, pulls) are in no snapshot or clone and no restore or
-- clone empties them (internal/snapshot's kept list), and they name people by id and name with no foreign key,
-- because a restore replaces the users table under them. Admins hold instance:backup and instance:clone
-- (00004_access).

-- Snapshots and restores (docs/backup-and-clone.md §1, internal/backup). These two tables are the record of what was
-- taken and restored, so they are never in a snapshot and a restore never empties them: restoring last week's
-- snapshot must not forget the snapshots taken since, or that it ran. For the same reason they name people by id and
-- name with no foreign key (a restore replaces the users table under them).

CREATE TABLE snapshots (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- scheduled, manual (Take a snapshot now, or the CLI) or uploaded (from another instance, to restore).
    kind                text NOT NULL CHECK (kind IN ('scheduled', 'manual', 'uploaded')),
    status              text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'ready', 'failed')),
    error               text NOT NULL DEFAULT '',
    -- Where the file is: a folder (SL_SNAPSHOTS_DIR) or the S3 bucket of Admin → Storage; key is its name there.
    destination         text NOT NULL CHECK (destination IN ('folder', 's3')),
    key                 text NOT NULL DEFAULT '' CHECK (key ~ '^[A-Za-z0-9/._-]*$'),
    size                bigint NOT NULL DEFAULT 0,
    include_attachments boolean NOT NULL DEFAULT false,
    -- From the snapshot's header once it is written (or read, for an upload).
    taken_at            timestamptz,
    schema_version      bigint,
    key_id              text NOT NULL DEFAULT '',
    instance            text NOT NULL DEFAULT '',
    rows                bigint NOT NULL DEFAULT 0,
    attachment_files    int NOT NULL DEFAULT 0,
    requested_by        uuid,
    requested_by_name   text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL DEFAULT now(),
    finished_at         timestamptz,
    -- While running, the worker taking it says it is alive; one silent for a minute is taken to have died.
    heartbeat_at        timestamptz,
    -- A scheduled snapshot remembers the time it was due, so the schedule compares due times with due times:
    -- comparing them with created_at (the database's clock) queued one twice whenever the database's clock was
    -- behind the worker's.
    scheduled_for       timestamptz
);
CREATE INDEX snapshots_created_idx ON snapshots (created_at DESC);
CREATE INDEX snapshots_pending_idx ON snapshots (created_at) WHERE status = 'pending';
ALTER TABLE snapshots ENABLE ROW LEVEL SECURITY;
REVOKE INSERT, UPDATE, DELETE ON snapshots FROM servicelater_app;
CREATE POLICY snapshots_select ON snapshots FOR SELECT TO servicelater_app USING (app_can('instance:backup'));

CREATE TABLE snapshot_restores (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id       uuid NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    status            text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'done', 'failed')),
    error             text NOT NULL DEFAULT '',
    -- A snapshot from an older schema: the database is migrated to it, loaded and migrated up again.
    change_schema     boolean NOT NULL DEFAULT false,
    requested_by      uuid,
    requested_by_name text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    started_at        timestamptz,
    finished_at       timestamptz,
    heartbeat_at      timestamptz
);
CREATE INDEX snapshot_restores_created_idx ON snapshot_restores (created_at DESC);
-- One restore at a time: a second is refused while one is pending or running.
CREATE UNIQUE INDEX snapshot_restores_one_idx ON snapshot_restores ((true)) WHERE status IN ('pending', 'running');
ALTER TABLE snapshot_restores ENABLE ROW LEVEL SECURITY;
REVOKE INSERT, UPDATE, DELETE ON snapshot_restores FROM servicelater_app;
CREATE POLICY snapshot_restores_select ON snapshot_restores FOR SELECT TO servicelater_app USING (app_can('instance:backup'));

-- Clone profiles and packages (docs/backup-and-clone.md §2, internal/clone). A profile says what a clone of this
-- instance takes; a package is one made from it, encrypted with a passphrase the admin chose, kept in a folder or S3
-- until someone downloads it. Packages are a record like snapshots: never in a snapshot or a clone, never emptied by a
-- restore, and they name people by id and name with no foreign key.

CREATE TABLE clone_profiles (
    -- A short name (uat, dev-small): a scheduled pull asks for a profile by it.
    name        text PRIMARY KEY CHECK (name ~ '^[a-z0-9][a-z0-9-]{0,39}$'),
    description text NOT NULL DEFAULT '',
    -- What it takes (clone.Profile): record types and filters, what comes with them, people, masking.
    config      jsonb NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE clone_profiles ENABLE ROW LEVEL SECURITY;
CREATE POLICY clone_profiles_all ON clone_profiles FOR ALL TO servicelater_app
    USING (app_can('instance:clone')) WITH CHECK (app_can('instance:clone'));

CREATE TABLE clone_packages (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- The profile it was made from, and that profile as it was then.
    profile           text NOT NULL,
    config            jsonb NOT NULL,
    status            text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'ready', 'failed')),
    error             text NOT NULL DEFAULT '',
    destination       text NOT NULL CHECK (destination IN ('folder', 's3')),
    key               text NOT NULL DEFAULT '' CHECK (key ~ '^[A-Za-z0-9/._-]*$'),
    size              bigint NOT NULL DEFAULT 0,
    -- The passphrase it is encrypted with, sealed under the secrets key until the worker has used it, then cleared.
    passphrase_key_id text NOT NULL DEFAULT '',
    passphrase_nonce  bytea,
    passphrase        bytea,
    taken_at          timestamptz,
    schema_version    bigint,
    rows              bigint NOT NULL DEFAULT 0,
    -- What it holds and what it left out (clone.Report).
    report            jsonb,
    requested_by      uuid,
    requested_by_name text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    finished_at       timestamptz,
    heartbeat_at      timestamptz
);
CREATE INDEX clone_packages_created_idx ON clone_packages (created_at DESC);
CREATE INDEX clone_packages_pending_idx ON clone_packages (created_at) WHERE status = 'pending';
ALTER TABLE clone_packages ENABLE ROW LEVEL SECURITY;
REVOKE INSERT, UPDATE, DELETE ON clone_packages FROM servicelater_app;
-- The sealed passphrase is never readable by people, even admins.
REVOKE SELECT ON clone_packages FROM servicelater_app;
GRANT SELECT (id, profile, config, status, error, destination, key, size, taken_at, schema_version, rows, report,
    requested_by, requested_by_name, created_at, finished_at, heartbeat_at) ON clone_packages TO servicelater_app;
CREATE POLICY clone_packages_select ON clone_packages FOR SELECT TO servicelater_app USING (app_can('instance:clone'));

-- Loading a clone package into this instance (docs/backup-and-clone.md §2, "Applying a clone"; internal/clone).
-- clone_loads is the record of packages uploaded here and applied: like snapshots it is in no snapshot or clone and
-- no restore or clone empties it, and it names people by id and name with no foreign key.

CREATE TABLE clone_loads (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- pulling (from the source: the worker is fetching it), uploaded (waiting to be applied), pending (asked for),
    -- running, done or failed.
    status            text NOT NULL DEFAULT 'uploaded' CHECK (status IN ('pulling', 'uploaded', 'pending', 'running', 'done', 'failed')),
    error             text NOT NULL DEFAULT '',
    destination       text NOT NULL CHECK (destination IN ('folder', 's3')),
    key               text NOT NULL DEFAULT '' CHECK (key ~ '^[A-Za-z0-9/._-]*$'),
    size              bigint NOT NULL DEFAULT 0,
    -- The package's plaintext header: where it came from, which profile, when, at which schema version.
    source            jsonb NOT NULL,
    -- What the target keeps of its own besides what it always keeps.
    keep_studio       boolean NOT NULL DEFAULT true,
    keep_people       boolean NOT NULL DEFAULT true,
    -- The passphrase, sealed under the secrets key from asking until the worker has used it.
    passphrase_key_id text NOT NULL DEFAULT '',
    passphrase_nonce  bytea,
    passphrase        bytea,
    -- What it brought and what the target kept (clone.LoadReport).
    report            jsonb,
    requested_by      uuid,
    requested_by_name text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    started_at        timestamptz,
    finished_at       timestamptz,
    heartbeat_at      timestamptz,
    -- A load may be pulled from the source (origin pull, docs §2 "Getting the package to the target") instead of
    -- uploaded. A pulled package is encrypted on disk with a passphrase derived from the secrets key pull_key_id
    -- names, so nobody types one to preview or apply it. A scheduled pull remembers the time it was due, and is
    -- applied as soon as it is fetched (apply_when_pulled).
    origin            text NOT NULL DEFAULT 'upload' CHECK (origin IN ('upload', 'pull')),
    pull_key_id       text NOT NULL DEFAULT '',
    scheduled_for     timestamptz,
    apply_when_pulled boolean NOT NULL DEFAULT false
);
CREATE INDEX clone_loads_created_idx ON clone_loads (created_at DESC);
-- One at a time, and one pull at a time.
CREATE UNIQUE INDEX clone_loads_one_idx ON clone_loads ((true)) WHERE status IN ('pending', 'running');
CREATE UNIQUE INDEX clone_loads_one_pull_idx ON clone_loads ((true)) WHERE status = 'pulling';
ALTER TABLE clone_loads ENABLE ROW LEVEL SECURITY;
REVOKE INSERT, UPDATE, DELETE ON clone_loads FROM servicelater_app;
REVOKE SELECT ON clone_loads FROM servicelater_app;
GRANT SELECT (id, status, error, destination, key, size, source, keep_studio, keep_people, report, requested_by,
    requested_by_name, created_at, started_at, finished_at, heartbeat_at, origin, pull_key_id, scheduled_for,
    apply_when_pulled) ON clone_loads TO servicelater_app;
CREATE POLICY clone_loads_select ON clone_loads FOR SELECT TO servicelater_app USING (app_can('instance:clone'));

-- People this instance keeps when a clone replaces its people (test agents, integration accounts): their passwords,
-- roles, groups, phone numbers and API keys survive, moved to production's id when production has the same person.
CREATE TABLE clone_keep_people (
    user_id  uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    added_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE clone_keep_people ENABLE ROW LEVEL SECURITY;
CREATE POLICY clone_keep_people_all ON clone_keep_people FOR ALL TO servicelater_app
    USING (app_can('instance:clone')) WITH CHECK (app_can('instance:clone'));

-- The scheduled pull (docs/backup-and-clone.md §2, "Getting the package to the target"): a UAT or development
-- instance fetches a fresh package from production over its API, on demand or on a schedule.

-- On the source: the keys that may pull a profile. A pull key belongs to one profile and does nothing else (it is not
-- an API key: it signs nobody in), so the key a target keeps can never be more than a way to get that profile's
-- package. Only a hash is kept, as for API keys.
CREATE TABLE clone_pull_keys (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    profile         text NOT NULL REFERENCES clone_profiles (name) ON DELETE CASCADE ON UPDATE CASCADE,
    name            text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    prefix          text NOT NULL,
    secret_hash     bytea NOT NULL UNIQUE,
    created_by_name text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_used_at    timestamptz,
    revoked_at      timestamptz
);
CREATE INDEX clone_pull_keys_profile_idx ON clone_pull_keys (profile);
ALTER TABLE clone_pull_keys ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON clone_pull_keys FROM servicelater_app;
GRANT SELECT (id, profile, name, prefix, created_by_name, created_at, last_used_at, revoked_at) ON clone_pull_keys TO servicelater_app;
GRANT INSERT ON clone_pull_keys TO servicelater_app;
GRANT UPDATE (revoked_at) ON clone_pull_keys TO servicelater_app;
CREATE POLICY clone_pull_keys_all ON clone_pull_keys FOR ALL TO servicelater_app
    USING (app_can('instance:clone')) WITH CHECK (app_can('instance:clone'));

-- On the source: every pull, whether it was given or refused after the key was known. Written as the system; like
-- clone_packages it is in no snapshot or clone and no restore empties it.
CREATE TABLE clone_pulls (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    profile     text NOT NULL,
    key_id      uuid,
    key_name    text NOT NULL DEFAULT '',
    -- running, done or failed (error says why).
    status      text NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'failed')),
    error       text NOT NULL DEFAULT '',
    size        bigint NOT NULL DEFAULT 0,
    rows        bigint NOT NULL DEFAULT 0,
    remote_addr text NOT NULL DEFAULT '',
    started_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    heartbeat_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX clone_pulls_started_idx ON clone_pulls (started_at DESC);
ALTER TABLE clone_pulls ENABLE ROW LEVEL SECURITY;
REVOKE INSERT, UPDATE, DELETE ON clone_pulls FROM servicelater_app;
CREATE POLICY clone_pulls_select ON clone_pulls FOR SELECT TO servicelater_app USING (app_can('instance:clone'));

-- +goose Down
DROP TABLE clone_pulls;
DROP TABLE clone_pull_keys;
DROP TABLE clone_keep_people;
DROP TABLE clone_loads;
DROP TABLE clone_packages;
DROP TABLE clone_profiles;
DROP TABLE snapshot_restores;
DROP TABLE snapshots;
