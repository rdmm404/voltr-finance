-- migrate:up
SET search_path TO transactions, public;

-- History of every change to a budget's lines. No foreign keys: it outlives what
-- it describes.
CREATE TABLE budget_change (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    budget_id BIGINT NOT NULL,
    kind VARCHAR NOT NULL CHECK (kind IN ('move', 'line_added', 'line_updated', 'line_deleted')),
    before_lines JSONB NOT NULL, -- the lines touched, as they were
    after_lines JSONB NOT NULL, -- and as they became
    reason TEXT NOT NULL DEFAULT '',
    actor TEXT NOT NULL DEFAULT '',
    changed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CHECK (kind <> 'move' OR btrim(reason) <> '')
);
CREATE INDEX idx_budget_change_budget ON budget_change(budget_id, id DESC);

CREATE FUNCTION budget_change_is_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'budget_change is append only' USING ERRCODE = 'restrict_violation';
END $$;
CREATE TRIGGER budget_change_no_rewrite BEFORE UPDATE OR DELETE ON budget_change
    FOR EACH ROW EXECUTE FUNCTION budget_change_is_append_only();
CREATE TRIGGER budget_change_no_truncate BEFORE TRUNCATE ON budget_change
    FOR EACH STATEMENT EXECUTE FUNCTION budget_change_is_append_only();

-- migrate:down
SET search_path TO transactions, public;

DROP TABLE IF EXISTS budget_change;
DROP FUNCTION IF EXISTS budget_change_is_append_only();
