-- regulus:reader-min 15
-- Passkeys of an account (#50): WebAuthn credentials, several per user. The
-- row goes away with the account (ON DELETE CASCADE). It only adds tables, so
-- the previous release starts on a database that has them (docs/updates.md).
--
-- credential is the credential record as go-webauthn returns it, in JSON
-- (credential id, public key, sign counter and flags). sign_count and
-- transports are copies for the list and for the counter check, and
-- last_used_at is written after each successful sign-in. A counter that goes
-- backwards means a cloned authenticator and refuses the sign-in.
CREATE TABLE user_passkeys (
    id             TEXT    NOT NULL PRIMARY KEY,
    user_id        INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name           TEXT    NOT NULL,
    credential     TEXT    NOT NULL,
    sign_count     INTEGER NOT NULL DEFAULT 0,
    transports     TEXT    NOT NULL DEFAULT '',
    created_at     TEXT    NOT NULL,
    last_used_at   TEXT
) STRICT;
CREATE INDEX user_passkeys_user ON user_passkeys (user_id);

-- A registration or sign-in ceremony that is in progress: the challenge the
-- authenticator must answer. It lasts a few minutes and is used once.
CREATE TABLE passkey_ceremonies (
    token_hash  TEXT    NOT NULL PRIMARY KEY,
    kind        TEXT    NOT NULL,
    user_id     INTEGER NOT NULL DEFAULT 0,
    session     TEXT    NOT NULL,
    expires_at  TEXT    NOT NULL
) STRICT;
CREATE INDEX passkey_ceremonies_expires ON passkey_ceremonies (expires_at);
