-- migrate:up
SET search_path TO transactions, public;

-- The part of a line that is its bills and subscriptions due that month. The rest
-- is set by hand, and allocation_amount stays the total.
ALTER TABLE budget_line ADD COLUMN recurring_amount NUMERIC(12, 2) NOT NULL DEFAULT 0;
ALTER TABLE budget_line ADD CONSTRAINT budget_line_recurring_amount_check
    CHECK (recurring_amount >= 0 AND recurring_amount <= allocation_amount);

-- History of every change to a budget's lines. No foreign keys: it outlives what
-- it describes.
CREATE TABLE budget_change (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    budget_id BIGINT NOT NULL,
    kind VARCHAR NOT NULL CHECK (kind IN ('move', 'line_added', 'line_updated', 'line_deleted', 'recurring')),
    before_lines JSONB NOT NULL, -- the lines touched, as they were
    after_lines JSONB NOT NULL, -- and as they became
    reason TEXT NOT NULL DEFAULT '',
    actor TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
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
ALTER TABLE budget_line DROP COLUMN IF EXISTS recurring_amount;
