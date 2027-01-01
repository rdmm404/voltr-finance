-- migrate:up
SET search_path TO transactions, public;

CREATE TABLE account (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    name VARCHAR NOT NULL CHECK (name <> ''),
    kind VARCHAR NOT NULL CHECK (kind IN ('chequing', 'card', 'savings', 'investment', 'pocket')),
    parent_account_id BIGINT, -- the savings account a pocket is a part of
    payment_day SMALLINT CHECK (payment_day BETWEEN 1 AND 31), -- 31 is the last day of any month
    closed_on DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (user_id, id),
    FOREIGN KEY (user_id, parent_account_id) REFERENCES account(user_id, id),
    CHECK ((kind = 'card') = (payment_day IS NOT NULL)),
    CHECK ((kind = 'pocket') = (parent_account_id IS NOT NULL)),
    CHECK (parent_account_id <> id)
);
CREATE UNIQUE INDEX idx_account_name ON account(user_id, lower(name));
CREATE UNIQUE INDEX idx_account_one_open_chequing ON account(user_id)
    WHERE kind = 'chequing' AND closed_on IS NULL;

CREATE FUNCTION cash_history_is_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% is append only', TG_TABLE_NAME USING ERRCODE = 'restrict_violation';
END $$;

-- What the bank showed at one moment. On cards a positive amount is money owed.
-- The opening one is where an account starts, a check is compared with what is
-- logged, and a value is what an investment was worth. No balance is stored: it
-- is the opening plus everything recorded on the account since. The bank does not
-- know pockets, so one has only an opening of zero, and its account's readings
-- hold what is in it.
CREATE TABLE account_reading (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id BIGINT NOT NULL REFERENCES account(id) ON DELETE CASCADE,
    kind VARCHAR NOT NULL CHECK (kind IN ('opening', 'check', 'value')),
    amount NUMERIC(12, 2) NOT NULL,
    as_of TIMESTAMPTZ NOT NULL,
    source VARCHAR NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'import')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX idx_account_reading_latest ON account_reading(account_id, as_of DESC, id DESC);
CREATE UNIQUE INDEX idx_account_reading_one_opening ON account_reading(account_id) WHERE kind = 'opening';
CREATE TRIGGER account_reading_no_update BEFORE UPDATE ON account_reading
    FOR EACH ROW EXECUTE FUNCTION cash_history_is_append_only();

-- A difference found by a check and accepted instead of explained. It counts
-- from the moment of that check.
CREATE TABLE account_adjustment (
    account_reading_id BIGINT PRIMARY KEY REFERENCES account_reading(id) ON DELETE CASCADE,
    amount NUMERIC(12, 2) NOT NULL CHECK (amount <> 0), -- added to the balance
    reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

-- Money between two of a user's own accounts. Paying a card is one.
CREATE TABLE account_transfer (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    from_account_id BIGINT NOT NULL,
    to_account_id BIGINT NOT NULL,
    amount NUMERIC(12, 2) NOT NULL CHECK (amount > 0),
    transferred_at TIMESTAMPTZ NOT NULL, -- noon in Toronto when only the day is known
    notes TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (user_id, from_account_id) REFERENCES account(user_id, id),
    FOREIGN KEY (user_id, to_account_id) REFERENCES account(user_id, id),
    CHECK (from_account_id <> to_account_id)
);
CREATE INDEX idx_account_transfer_user ON account_transfer(user_id, transferred_at DESC, id DESC);

-- NULL on everything older than the accounts. Only the author's own account fits.
ALTER TABLE transaction ADD COLUMN account_id BIGINT;
ALTER TABLE transaction ADD CONSTRAINT transaction_account_fkey
    FOREIGN KEY (author_id, account_id) REFERENCES account(user_id, id);
CREATE INDEX idx_transaction_account ON transaction(account_id) WHERE account_id IS NOT NULL;

CREATE TABLE transaction_checkpoint (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    complete_through DATE NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_transaction_checkpoint_user ON transaction_checkpoint(user_id, id DESC);
CREATE TRIGGER transaction_checkpoint_no_update BEFORE UPDATE ON transaction_checkpoint
    FOR EACH ROW EXECUTE FUNCTION cash_history_is_append_only();

CREATE TABLE income_source (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    name VARCHAR NOT NULL CHECK (name <> ''),
    frequency VARCHAR NOT NULL CHECK (frequency IN ('weekly', 'biweekly', 'semimonthly', 'monthly')),
    anchor_on DATE NOT NULL,
    second_day SMALLINT CHECK (second_day BETWEEN 1 AND 31),
    fixed_net NUMERIC(12, 2) CHECK (fixed_net > 0), -- the usual take-home, for a job without a salary_rate
    ends_on DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK ((frequency = 'semimonthly') = (second_day IS NOT NULL))
);
CREATE UNIQUE INDEX idx_income_source_open_name ON income_source(user_id, lower(name)) WHERE ends_on IS NULL;

-- What a job holds back besides income tax, CPP and EI, whose rules are in the
-- code. A job without a row has no retirement savings and an ordinary tax rate.
CREATE TABLE payroll (
    income_source_id BIGINT PRIMARY KEY REFERENCES income_source(id) ON DELETE CASCADE,
    retirement_percent NUMERIC(5, 2) NOT NULL DEFAULT 0 CHECK (retirement_percent BETWEEN 0 AND 100), -- of gross
    retirement_from DATE CHECK (EXTRACT(DAY FROM retirement_from) = 1), -- NULL is always
    tax_at_source BOOLEAN NOT NULL DEFAULT FALSE, -- those savings lower the income tax of each pay
    withholding_scale NUMERIC(8, 6) NOT NULL DEFAULT 1 CHECK (withholding_scale > 0), -- matches income tax to real payslips
    note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Yearly gross salary from a day on. The earliest also covers the time before it.
CREATE TABLE salary_rate (
    income_source_id BIGINT NOT NULL REFERENCES payroll(income_source_id) ON DELETE CASCADE,
    effective_on DATE NOT NULL,
    annual NUMERIC(12, 2) NOT NULL CHECK (annual > 0),
    note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (income_source_id, effective_on)
);

-- What the employer adds for each dollar of retirement savings, up to a percent
-- of gross and from where the tier below it ends. It never changes take-home.
CREATE TABLE match_tier (
    income_source_id BIGINT NOT NULL REFERENCES payroll(income_source_id) ON DELETE CASCADE,
    up_to_percent NUMERIC(5, 2) NOT NULL CHECK (up_to_percent > 0 AND up_to_percent <= 100),
    rate NUMERIC(6, 4) NOT NULL CHECK (rate >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (income_source_id, up_to_percent)
);

-- A fixed amount taken after tax from every pay, such as insurance.
CREATE TABLE pay_deduction (
    income_source_id BIGINT NOT NULL REFERENCES payroll(income_source_id) ON DELETE CASCADE,
    name VARCHAR NOT NULL CHECK (name <> ''),
    per_pay NUMERIC(12, 2) NOT NULL CHECK (per_pay >= 0),
    note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (income_source_id, name)
);

-- Only pays that were scheduled or touched have a row.
CREATE TABLE paycheque (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    income_source_id BIGINT NOT NULL REFERENCES income_source(id) ON DELETE CASCADE,
    pay_on DATE NOT NULL,
    origin VARCHAR NOT NULL CHECK (origin IN ('schedule', 'manual')),
    expected_amount NUMERIC(12, 2) CHECK (expected_amount >= 0), -- take-home given for this pay; NULL follows the source
    gross_amount NUMERIC(12, 2) CHECK (gross_amount >= 0), -- kept once received, so later raises do not change it
    received_at TIMESTAMPTZ, -- noon in Toronto when only the day is known
    received_amount NUMERIC(12, 2) CHECK (received_amount >= 0),
    waiting_as_of TIMESTAMPTZ, -- when someone last said this pay had not landed
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (income_source_id, pay_on),
    CHECK ((received_at IS NULL) = (received_amount IS NULL)),
    CHECK (waiting_as_of IS NULL OR received_at IS NULL),
    CHECK (gross_amount IS NULL OR received_at IS NOT NULL)
);

-- A one-off cost, or a bill or subscription that repeats.
CREATE TABLE planned_cost (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    name VARCHAR NOT NULL CHECK (name <> ''),
    kind VARCHAR NOT NULL DEFAULT 'one_off' CHECK (kind IN ('one_off', 'bill', 'subscription')),
    amount NUMERIC(12, 2) NOT NULL CHECK (amount > 0), -- until the first planned_cost_price
    varies BOOLEAN NOT NULL DEFAULT FALSE, -- the amount is only about right
    first_due_on DATE NOT NULL,
    every_count INTEGER CHECK (every_count BETWEEN 1 AND 120),
    every_unit VARCHAR CHECK (every_unit IN ('week', 'month', 'year')),
    save_up BOOLEAN, -- put money by for it ahead of time; NULL follows cash_settings
    save_from DATE CHECK (EXTRACT(DAY FROM save_from) = 1), -- the month that starts; NULL is when it was added
    -- What was postponed of that. All are the first of a month.
    save_due_on DATE, -- the due date that what follows is for
    save_spread_from DATE CHECK (EXTRACT(DAY FROM save_spread_from) = 1), -- save_spread_base is put by until then, the rest evenly from then on
    save_spread_base NUMERIC(12, 2) CHECK (save_spread_base >= 0),
    save_paused_from DATE CHECK (EXTRACT(DAY FROM save_paused_from) = 1), -- nothing more is put by from here
    save_paused_until DATE CHECK (EXTRACT(DAY FROM save_paused_until) = 1), -- until here, when it catches up
    ends_on DATE, -- before first_due_on cancels the cost
    category_id BIGINT REFERENCES category(id),
    household_id BIGINT REFERENCES household(id),
    paid_from_account_id BIGINT, -- NULL is the open chequing account; money for the cost is put by here
    budget_month_offset SMALLINT NOT NULL DEFAULT 0 CHECK (budget_month_offset IN (0, 1)),
    notes TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id, paid_from_account_id) REFERENCES account(user_id, id),
    CHECK (category_id IS NOT NULL OR (household_id IS NULL AND budget_month_offset = 0)),
    CHECK ((kind = 'one_off') = (every_count IS NULL)),
    CHECK ((every_count IS NULL) = (every_unit IS NULL)),
    CHECK (save_from IS NULL OR save_up IS NOT FALSE),
    CHECK ((save_spread_from IS NULL) = (save_spread_base IS NULL)),
    CHECK ((save_due_on IS NULL) = (save_spread_from IS NULL AND save_paused_from IS NULL)),
    CHECK ((save_paused_from IS NULL) = (save_paused_until IS NULL) AND save_paused_from < save_paused_until)
);
CREATE UNIQUE INDEX idx_planned_cost_open_name ON planned_cost(user_id, lower(name)) WHERE ends_on IS NULL;

-- What a repeating payment is called on statements, besides its own name.
CREATE TABLE planned_cost_statement_name (
    planned_cost_id BIGINT NOT NULL REFERENCES planned_cost(id) ON DELETE CASCADE,
    name VARCHAR NOT NULL CHECK (name <> ''),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (planned_cost_id, name)
);

-- Later prices. Earlier due dates keep the price they had.
CREATE TABLE planned_cost_price (
    planned_cost_id BIGINT NOT NULL REFERENCES planned_cost(id) ON DELETE CASCADE,
    starts_on DATE NOT NULL,
    amount NUMERIC(12, 2) NOT NULL CHECK (amount > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (planned_cost_id, starts_on)
);

-- Only touched due dates have a row. due_on is the date the rule gives. What has
-- been paid comes from the linked transactions. Expected is paid once they add up
-- to the amount, or for a cost that varies with the first of them. Open says that
-- more is coming, and paid that nothing more is, whatever they add up to.
CREATE TABLE planned_cost_occurrence (
    planned_cost_id BIGINT NOT NULL REFERENCES planned_cost(id) ON DELETE CASCADE,
    due_on DATE NOT NULL,
    moved_to DATE,
    amount NUMERIC(12, 2) CHECK (amount > 0),
    status VARCHAR NOT NULL CHECK (status IN ('expected', 'open', 'paid', 'skipped')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (planned_cost_id, due_on)
);

-- The transactions that paid a due date. Each pays at most one.
CREATE TABLE planned_cost_payment (
    transaction_id BIGINT PRIMARY KEY REFERENCES transaction(id),
    planned_cost_id BIGINT NOT NULL,
    due_on DATE NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (planned_cost_id, due_on) REFERENCES planned_cost_occurrence(planned_cost_id, due_on) ON DELETE CASCADE
);
CREATE INDEX idx_planned_cost_payment_due ON planned_cost_payment(planned_cost_id, due_on);

-- Transactions a person said do not pay a cost, so its name alone does not link them again.
CREATE TABLE planned_cost_unlinked (
    planned_cost_id BIGINT NOT NULL REFERENCES planned_cost(id) ON DELETE CASCADE,
    transaction_id BIGINT NOT NULL REFERENCES transaction(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (planned_cost_id, transaction_id)
);

CREATE TABLE cash_settings (
    user_id BIGINT PRIMARY KEY REFERENCES users(id),
    cushion NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (cushion >= 0),
    horizon_days INTEGER NOT NULL DEFAULT 14 CHECK (horizon_days BETWEEN 0 AND 366),
    max_age_days INTEGER NOT NULL DEFAULT 3 CHECK (max_age_days >= 0), -- of logged transactions
    check_days INTEGER NOT NULL DEFAULT 14 CHECK (check_days >= 1), -- between bank checks
    save_from_months INTEGER NOT NULL DEFAULT 3 CHECK (save_from_months BETWEEN 1 AND 120), -- bills this rare are saved for
    save_min_amount NUMERIC(12, 2) NOT NULL DEFAULT 100 CHECK (save_min_amount >= 0), -- and only from this amount on
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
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
DROP TABLE IF EXISTS planned_cost_unlinked;
DROP TABLE IF EXISTS planned_cost_payment;
DROP TABLE IF EXISTS planned_cost_occurrence;
DROP TABLE IF EXISTS planned_cost_price;
DROP TABLE IF EXISTS planned_cost_statement_name;
DROP TABLE IF EXISTS planned_cost;
DROP TABLE IF EXISTS paycheque;
DROP TABLE IF EXISTS pay_deduction;
DROP TABLE IF EXISTS match_tier;
DROP TABLE IF EXISTS salary_rate;
DROP TABLE IF EXISTS payroll;
DROP TABLE IF EXISTS income_source;
DROP TABLE IF EXISTS transaction_checkpoint;
ALTER TABLE transaction DROP COLUMN IF EXISTS account_id;
DROP TABLE IF EXISTS account_transfer;
DROP TABLE IF EXISTS account_adjustment;
DROP TABLE IF EXISTS account_reading;
DROP TABLE IF EXISTS account;
DROP FUNCTION IF EXISTS cash_history_is_append_only();
