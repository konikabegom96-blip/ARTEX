-- Operator-authored POC/EXP methodology entries. These sit beside the embedded
-- read-only pack (pocpack/pocs.json) and are merged into the same browse/search
-- API and agent tools. Only text is stored; nothing here is executed.
CREATE TABLE IF NOT EXISTS poc_entries (
    id          BIGSERIAL PRIMARY KEY,
    title       TEXT NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
    category    TEXT NOT NULL CHECK (category ~ '^[a-z0-9][a-z0-9_-]{0,63}$'),
    tags        JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(tags) = 'array'),
    summary     TEXT NOT NULL DEFAULT '' CHECK (char_length(summary) <= 400),
    content     TEXT NOT NULL CHECK (char_length(btrim(content)) BETWEEN 1 AND 120000),
    source      TEXT NOT NULL DEFAULT 'manual' CHECK (char_length(source) <= 500),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_poc_entries_updated ON poc_entries(updated_at DESC, id DESC);
DROP TRIGGER IF EXISTS trg_poc_entries_upd ON poc_entries;
CREATE TRIGGER trg_poc_entries_upd BEFORE UPDATE ON poc_entries
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
