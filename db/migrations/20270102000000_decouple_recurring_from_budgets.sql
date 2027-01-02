-- migrate:up
SET search_path TO transactions, public;

ALTER TABLE budget_line DROP CONSTRAINT IF EXISTS budget_line_recurring_amount_check;
ALTER TABLE budget_line DROP COLUMN IF EXISTS recurring_amount;

-- migrate:down
SET search_path TO transactions, public;

ALTER TABLE budget_line ADD COLUMN recurring_amount NUMERIC(12, 2) NOT NULL DEFAULT 0;
ALTER TABLE budget_line ADD CONSTRAINT budget_line_recurring_amount_check
    CHECK (recurring_amount >= 0 AND recurring_amount <= allocation_amount);
