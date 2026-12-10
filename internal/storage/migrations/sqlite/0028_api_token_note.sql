-- regulus:reader-min 15
-- A short description of what a token is for. Added for #780: a token can be
-- renamed and given a note after it is made. Existing rows get an empty note.
ALTER TABLE api_tokens ADD COLUMN note TEXT NOT NULL DEFAULT '';
