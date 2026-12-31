-- Remember which proxy-pool rows came from the saved subscription feed.
-- Refresh may relabel, disable or add its own rows, but must never modify a
-- manually created row. Rows imported before this migration have no
-- provenance and therefore stay manual (false) rather than being guessed.
ALTER TABLE proxy_pool
    ADD COLUMN IF NOT EXISTS subscription_managed BOOLEAN NOT NULL DEFAULT false;
