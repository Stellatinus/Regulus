-- regulus:reader-min 15
-- Renewal of an agent's client certificate (#128). The hub puts the new serial
-- in cert_serial and keeps the old one in cert_prev_serial until
-- cert_prev_until, or until the agent connects with the new one, so that a
-- renewal whose answer never reached the agent does not lock it out. It only
-- adds two nullable columns, so the previous release starts on a database that
-- has them (docs/updates.md).
ALTER TABLE agents ADD COLUMN cert_prev_serial TEXT;
ALTER TABLE agents ADD COLUMN cert_prev_until  TEXT;
