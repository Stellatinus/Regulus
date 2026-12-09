-- regulus:reader-min 15
-- The profile of an account (#864): first name, last name, email address and a
-- profile picture. They are kept apart from `users` so that the table the login
-- reads is not touched, and they go away with the account (ON DELETE CASCADE).
-- It only adds a table, so the previous release starts on a database that has
-- it (docs/updates.md). A user without a row has an empty profile.
--
-- picture is the image as the browser sent it, checked by the hub (PNG or JPEG,
-- at most 256 KiB and 1024 x 1024 pixels); picture_type says which.
CREATE TABLE user_profiles (
    user_id      INTEGER NOT NULL PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    first_name   TEXT    NOT NULL DEFAULT '',
    last_name    TEXT    NOT NULL DEFAULT '',
    email        TEXT    NOT NULL DEFAULT '',
    picture      BLOB,
    picture_type TEXT    NOT NULL DEFAULT '',
    updated_at   TEXT    NOT NULL
) STRICT;
