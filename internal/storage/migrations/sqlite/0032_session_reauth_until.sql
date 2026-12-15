-- Configurable step-up re-authentication window (#702): when the current
-- proof of the password (and second factor) expires for this session. NULL,
-- for sessions created before this column existed, falls back to
-- reauth_at + StepUpWindow (5 minutes) so an upgrade keeps the previous
-- behaviour.
ALTER TABLE sessions ADD COLUMN reauth_until TEXT;
