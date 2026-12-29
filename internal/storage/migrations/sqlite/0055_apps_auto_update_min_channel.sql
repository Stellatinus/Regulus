-- regulus:reader-min 35
-- Minimum stability channel for automatic app updates (#1414).

ALTER TABLE apps_auto_update
    ADD COLUMN min_channel TEXT NOT NULL DEFAULT 'stable' CHECK (min_channel IN ('alpha', 'beta', 'stable'));
