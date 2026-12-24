-- migrate:up
SET search_path TO transactions, public;

CREATE TABLE account (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    name VARCHAR NOT NULL CHECK (name <> ''),
    kind VARCHAR NOT NULL CHECK (kind IN ('chequing', 'card', 'savings', 'investment')),
    closed_on DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (user_id, id)
);
CREATE UNIQUE INDEX idx_account_name ON account(user_id, lower(name));
CREATE UNIQUE INDEX idx_account_one_open_chequing ON account(user_id)
    WHERE kind = 'chequing' AND closed_on IS NULL;

CREATE FUNCTION cash_history_is_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% is append only', TG_TABLE_NAME USING ERRCODE = 'restrict_violation';
END $$;

-- On card accounts a positive amount is money owed.
CREATE TABLE balance_snapshot (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id BIGINT NOT NULL REFERENCES account(id) ON DELETE CASCADE,
    amount NUMERIC(12, 2) NOT NULL,
    as_of TIMESTAMPTZ NOT NULL,
    source VARCHAR NOT NULL CHECK (source IN ('manual', 'import')),
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_balance_snapshot_latest ON balance_snapshot(account_id, as_of DESC, recorded_at DESC, id DESC);
CREATE TRIGGER balance_snapshot_no_update BEFORE UPDATE ON balance_snapshot
    FOR EACH ROW EXECUTE FUNCTION cash_history_is_append_only();

CREATE TABLE transaction_checkpoint (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    complete_through DATE NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_transaction_checkpoint_user ON transaction_checkpoint(user_id, id DESC);
CREATE TRIGGER transaction_checkpoint_no_update BEFORE UPDATE ON transaction_checkpoint
    FOR EACH ROW EXECUTE FUNCTION cash_history_is_append_only();

CREATE TABLE income_source (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    name VARCHAR NOT NULL CHECK (name <> ''),
    pattern VARCHAR NOT NULL CHECK (pattern IN ('weekly', 'biweekly', 'semimonthly', 'monthly')),
    anchor_on DATE NOT NULL,
    second_day SMALLINT CHECK (second_day BETWEEN 1 AND 31),
    amount NUMERIC(12, 2) NOT NULL CHECK (amount > 0),
    ends_on DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK ((pattern = 'semimonthly') = (second_day IS NOT NULL))
);
CREATE UNIQUE INDEX idx_income_source_open_name ON income_source(user_id, lower(name)) WHERE ends_on IS NULL;

-- Only pays that were scheduled or touched have a row.
CREATE TABLE paycheque (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    income_source_id BIGINT NOT NULL REFERENCES income_source(id) ON DELETE CASCADE,
    pay_on DATE NOT NULL,
    origin VARCHAR NOT NULL CHECK (origin IN ('schedule', 'manual')),
    expected_amount NUMERIC(12, 2) CHECK (expected_amount >= 0), -- NULL follows the source
    received_on DATE,
    received_at TIMESTAMPTZ,
    received_amount NUMERIC(12, 2) CHECK (received_amount >= 0),
    set_aside_amount NUMERIC(12, 2) CHECK (set_aside_amount >= 0), -- NULL follows the rules, 0 is none
    moved_on DATE,
    moved_at TIMESTAMPTZ,
    waiting_as_of TIMESTAMPTZ, -- when someone last said this pay had not landed
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (income_source_id, pay_on),
    CHECK ((received_on IS NULL) = (received_amount IS NULL)),
    CHECK (received_at IS NULL OR received_on IS NOT NULL),
    CHECK (moved_at IS NULL OR moved_on IS NOT NULL),
    CHECK (waiting_as_of IS NULL OR received_on IS NULL)
);

CREATE TABLE set_aside_rule (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    income_source_id BIGINT NOT NULL REFERENCES income_source(id) ON DELETE CASCADE,
    pay_of_month SMALLINT CHECK (pay_of_month BETWEEN 1 AND 5), -- NULL is every pay
    amount NUMERIC(12, 2) CHECK (amount > 0), -- NULL is the whole pay
    starts_on DATE NOT NULL,
    ends_on DATE -- before starts_on cancels the rule
);

CREATE TABLE planned_cost (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    name VARCHAR NOT NULL CHECK (name <> ''),
    amount NUMERIC(12, 2) NOT NULL CHECK (amount > 0),
    first_due_on DATE NOT NULL,
    every_months INTEGER CHECK (every_months BETWEEN 1 AND 120), -- NULL is a one-off
    ends_on DATE, -- before first_due_on cancels the cost
    category_id BIGINT REFERENCES category(id),
    household_id BIGINT REFERENCES household(id),
    paid_from_account_id BIGINT, -- NULL is the open chequing account
    budget_month_offset SMALLINT NOT NULL DEFAULT 0 CHECK (budget_month_offset IN (0, 1)),
    confidence VARCHAR NOT NULL DEFAULT 'confirmed' CHECK (confidence IN ('confirmed', 'assumed', 'rough')),
    notes TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id, paid_from_account_id) REFERENCES account(user_id, id),
    CHECK (category_id IS NOT NULL OR (household_id IS NULL AND budget_month_offset = 0))
);
CREATE UNIQUE INDEX idx_planned_cost_open_name ON planned_cost(user_id, lower(name)) WHERE ends_on IS NULL;

-- Only touched due dates have a row. due_on is the date the rule gives.
CREATE TABLE planned_cost_occurrence (
    planned_cost_id BIGINT NOT NULL REFERENCES planned_cost(id) ON DELETE CASCADE,
    due_on DATE NOT NULL,
    moved_to DATE,
    amount NUMERIC(12, 2) CHECK (amount > 0),
    status VARCHAR NOT NULL CHECK (status IN ('expected', 'paid', 'skipped')),
    paid_on DATE,
    paid_at TIMESTAMPTZ,
    paid_from_account_id BIGINT REFERENCES account(id),
    transaction_id BIGINT UNIQUE REFERENCES transaction(id),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (planned_cost_id, due_on),
    CHECK ((status = 'paid') = (paid_on IS NOT NULL)),
    CHECK (paid_at IS NULL OR paid_on IS NOT NULL),
    CHECK (status = 'paid' OR (paid_from_account_id IS NULL AND transaction_id IS NULL))
);

CREATE TABLE cash_settings (
    user_id BIGINT PRIMARY KEY REFERENCES users(id),
    cushion NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (cushion >= 0),
    horizon_days INTEGER NOT NULL DEFAULT 14 CHECK (horizon_days BETWEEN 0 AND 366),
    max_age_days INTEGER NOT NULL DEFAULT 3 CHECK (max_age_days >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- A transaction stored at exactly midnight UTC is a date without a time, and
-- Toronto would read it as the day before. Keep its date: noon in Toronto.
UPDATE transaction
SET transaction_date = ((transaction_date AT TIME ZONE 'UTC')::DATE + TIME '12:00') AT TIME ZONE 'America/Toronto'
WHERE (transaction_date AT TIME ZONE 'UTC')::TIME = TIME '00:00';

-- migrate:down
SET search_path TO transactions, public;

-- The transaction dates stay at noon: which rows were at midnight is not kept.
DROP TABLE IF EXISTS cash_settings;
DROP TABLE IF EXISTS planned_cost_occurrence;
DROP TABLE IF EXISTS planned_cost;
DROP TABLE IF EXISTS set_aside_rule;
DROP TABLE IF EXISTS paycheque;
DROP TABLE IF EXISTS income_source;
DROP TABLE IF EXISTS transaction_checkpoint;
DROP TABLE IF EXISTS balance_snapshot;
DROP TABLE IF EXISTS account;
DROP FUNCTION IF EXISTS cash_history_is_append_only();
