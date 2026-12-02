-- regulus:reader-min 15
-- Quick commands of the hub's terminal: a user's own list of commands and
-- chains of commands (name, one to twenty steps, stop on error) that the
-- dashboard shows as buttons. They are a preference of the account, so they go
-- away with it (ON DELETE CASCADE). It only adds a table, so the previous
-- release starts on a database that has it (docs/updates.md).
--
-- id is made by the hub and stays the same when the list is saved again;
-- position is the order the user chose; steps_json is the JSON array of steps
-- ([{"command": "..."}]). A row with the empty id and position -1 is not a
-- command: it marks that the default set was already given to the user, so that
-- a list the user emptied is not filled again; the API never returns it.
CREATE TABLE terminal_quick_commands (
    user_id       INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    id            TEXT    NOT NULL,
    position      INTEGER NOT NULL,
    name          TEXT    NOT NULL,
    steps_json    TEXT    NOT NULL,
    stop_on_error INTEGER NOT NULL DEFAULT 1 CHECK (stop_on_error IN (0, 1)),
    updated_at    TEXT    NOT NULL,
    PRIMARY KEY (user_id, id)
) STRICT;
