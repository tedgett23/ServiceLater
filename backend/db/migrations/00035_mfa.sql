-- +goose Up
-- Two-step sign-in (security review M5): a person's authenticator secret, sealed with the server's secrets key (the
-- key is never in the database), the last time step used (a code works once), and the hashes of their one-time
-- recovery codes. enabled_at is null while they are setting it up. Owner-only, like user_credentials: RLS on, no
-- policies, nothing granted to the app role; only db.WithSystem in the auth service reads or writes it.
CREATE TABLE user_mfa (
    user_id        uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    key_id         text NOT NULL,
    nonce          bytea NOT NULL,
    ciphertext     bytea NOT NULL,
    last_step      bigint NOT NULL DEFAULT 0,
    recovery       text[] NOT NULL DEFAULT '{}',
    enabled_at     timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE user_mfa ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON user_mfa FROM servicelater_app;

-- +goose Down
DROP TABLE user_mfa;
