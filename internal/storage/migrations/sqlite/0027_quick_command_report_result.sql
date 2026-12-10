-- regulus:reader-min 15
-- Whether a quick command reports the result of each step (#722): the
-- dashboard adds a printf with the exit status after a step only when this is
-- on. An existing row gets 1, so a command saved before this change keeps the
-- behaviour it had; a dashboard from before this change does not send the
-- field and the hub reads it as 1 too. It only adds a column, so the previous
-- release starts on a database that has it (docs/updates.md).
ALTER TABLE terminal_quick_commands ADD COLUMN report_result INTEGER NOT NULL DEFAULT 1 CHECK (report_result IN (0, 1));
