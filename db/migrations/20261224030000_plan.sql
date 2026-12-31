-- migrate:up
SET search_path TO transactions, public;

-- The plan adds only what the cash side does not already record. Balances, pay
-- calendars, budgets, planned costs and the chequing floor stay where they are.

-- ---- goals ----

CREATE TABLE goal (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    name VARCHAR NOT NULL CHECK (name <> ''),
    kind VARCHAR NOT NULL CHECK (kind IN ('keep', 'buy')),
    priority INTEGER NOT NULL,
    spend_rule VARCHAR CHECK (spend_rule IN ('funded', 'month')), -- NULL for keep
    spend_on DATE CHECK (EXTRACT(DAY FROM spend_on) = 1),
    advance_amount NUMERIC(12, 2) CHECK (advance_amount > 0),
    advance_on DATE CHECK (EXTRACT(DAY FROM advance_on) = 1),
    monthly_cost NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (monthly_cost >= 0),
    -- What the goal lacks comes from chequing. The pay_goal_shortfalls
    -- correction wins: while it is on, every goal is treated as TRUE. FALSE
    -- reproduces the imported page; a goal is TRUE unless someone says so.
    pays_shortfall BOOLEAN NOT NULL DEFAULT TRUE,
    account_id BIGINT,
    -- A fact about the account, kept here because the cash side has no column
    -- for it. Goals sharing an account must agree; the service enforces it.
    registered BOOLEAN NOT NULL DEFAULT FALSE,
    borrow_rank SMALLINT, -- NULL is never borrowed from
    private BOOLEAN NOT NULL DEFAULT FALSE,
    status VARCHAR NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'paused', 'done')),
    confidence VARCHAR NOT NULL DEFAULT 'confirmed' CHECK (confidence IN ('confirmed', 'assumed', 'rough')),
    note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id, account_id) REFERENCES account(user_id, id),
    UNIQUE (user_id, id),
    CHECK ((kind = 'keep') = (spend_rule IS NULL)),
    CHECK ((spend_rule IS NOT DISTINCT FROM 'month') = (spend_on IS NOT NULL)),
    CHECK ((advance_amount IS NULL) = (advance_on IS NULL)),
    CHECK (kind = 'buy' OR (advance_amount IS NULL AND monthly_cost = 0))
);
-- A finished goal frees its name, so a second trip can be called the same.
CREATE UNIQUE INDEX idx_goal_name ON goal(user_id, lower(name)) WHERE status <> 'done';

-- A goal's target is the sum of its parts; a plain total is one part.
CREATE TABLE goal_part (
    goal_id BIGINT NOT NULL REFERENCES goal(id) ON DELETE CASCADE,
    position SMALLINT NOT NULL,
    name VARCHAR NOT NULL DEFAULT '',
    amount NUMERIC(12, 2) NOT NULL CHECK (amount >= 0),
    confidence VARCHAR NOT NULL DEFAULT 'confirmed' CHECK (confidence IN ('confirmed', 'assumed', 'rough')),
    note TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (goal_id, position)
);

-- Splits an account that several goals share. Append only; negative takes back.
CREATE TABLE goal_earmark (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    goal_id BIGINT NOT NULL REFERENCES goal(id),
    amount NUMERIC(12, 2) NOT NULL CHECK (amount <> 0),
    effective_on DATE NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_goal_earmark_goal ON goal_earmark(goal_id, effective_on);
CREATE TRIGGER goal_earmark_no_update BEFORE UPDATE ON goal_earmark
    FOR EACH ROW EXECUTE FUNCTION cash_history_is_append_only();

-- A cost dated from a goal, such as a test some months after a purchase. A cost
-- with a date of its own is a planned_cost.
CREATE TABLE goal_follow_cost (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    goal_id BIGINT NOT NULL,
    name VARCHAR NOT NULL CHECK (name <> ''),
    amount NUMERIC(12, 2) NOT NULL CHECK (amount > 0),
    months_after INTEGER NOT NULL CHECK (months_after >= 0),
    not_before DATE CHECK (EXTRACT(DAY FROM not_before) = 1),
    confidence VARCHAR NOT NULL DEFAULT 'confirmed' CHECK (confidence IN ('confirmed', 'assumed', 'rough')),
    note TEXT NOT NULL DEFAULT '',
    FOREIGN KEY (user_id, goal_id) REFERENCES goal(user_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX idx_goal_follow_cost_name ON goal_follow_cost(goal_id, lower(name));

-- A planned cost that should fall before a goal is spent; the forecast warns.
CREATE TABLE goal_prerequisite (
    goal_id BIGINT NOT NULL REFERENCES goal(id) ON DELETE CASCADE,
    planned_cost_id BIGINT NOT NULL REFERENCES planned_cost(id) ON DELETE CASCADE,
    PRIMARY KEY (goal_id, planned_cost_id)
);

-- ---- payroll ----

CREATE TABLE payroll (
    income_source_id BIGINT PRIMARY KEY REFERENCES income_source(id) ON DELETE CASCADE,
    retirement_percent NUMERIC(5, 2) NOT NULL DEFAULT 0 CHECK (retirement_percent BETWEEN 0 AND 100),
    retirement_from DATE CHECK (EXTRACT(DAY FROM retirement_from) = 1),
    tax_at_source BOOLEAN NOT NULL DEFAULT FALSE,
    refund_month SMALLINT CHECK (refund_month BETWEEN 1 AND 12),
    -- Calibrates computed tax to what is really withheld.
    withholding_scale NUMERIC(8, 6) NOT NULL DEFAULT 1 CHECK (withholding_scale > 0),
    -- Members of this household count the income in their own forecast. They are
    -- not shown the salary, but may be able to work it out from the totals.
    shared_household_id BIGINT REFERENCES household(id),
    confidence VARCHAR NOT NULL DEFAULT 'confirmed' CHECK (confidence IN ('confirmed', 'assumed', 'rough')),
    note TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- The latest row at or before a date is the gross salary then.
CREATE TABLE salary_rate (
    income_source_id BIGINT NOT NULL REFERENCES payroll(income_source_id) ON DELETE CASCADE,
    effective_on DATE NOT NULL,
    annual NUMERIC(12, 2) NOT NULL CHECK (annual > 0),
    confidence VARCHAR NOT NULL DEFAULT 'confirmed' CHECK (confidence IN ('confirmed', 'assumed', 'rough')),
    note TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (income_source_id, effective_on)
);

-- Cumulative tiers: up to 1% matched at 1.0, then up to 8% at 0.5, and so on.
CREATE TABLE match_tier (
    income_source_id BIGINT NOT NULL REFERENCES payroll(income_source_id) ON DELETE CASCADE,
    up_to_percent NUMERIC(5, 2) NOT NULL CHECK (up_to_percent > 0),
    rate NUMERIC(6, 4) NOT NULL CHECK (rate >= 0),
    PRIMARY KEY (income_source_id, up_to_percent)
);

CREATE TABLE pay_deduction (
    income_source_id BIGINT NOT NULL REFERENCES payroll(income_source_id) ON DELETE CASCADE,
    name VARCHAR NOT NULL CHECK (name <> ''),
    per_pay NUMERIC(12, 2) NOT NULL CHECK (per_pay >= 0),
    confidence VARCHAR NOT NULL DEFAULT 'confirmed' CHECK (confidence IN ('confirmed', 'assumed', 'rough')),
    note TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (income_source_id, name)
);

-- Totals off a payslip. Without one, a mid-year forecast estimates them.
CREATE TABLE payroll_year_to_date (
    income_source_id BIGINT NOT NULL REFERENCES payroll(income_source_id) ON DELETE CASCADE,
    through_on DATE NOT NULL,
    gross NUMERIC(12, 2) NOT NULL CHECK (gross >= 0),
    cpp NUMERIC(12, 2) NOT NULL CHECK (cpp >= 0),
    cpp2 NUMERIC(12, 2) NOT NULL CHECK (cpp2 >= 0),
    ei NUMERIC(12, 2) NOT NULL CHECK (ei >= 0),
    retirement NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (retirement >= 0),
    tax_saved NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (tax_saved >= 0),
    last_year_tax_saved NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (last_year_tax_saved >= 0),
    confidence VARCHAR NOT NULL DEFAULT 'confirmed' CHECK (confidence IN ('confirmed', 'assumed', 'rough')),
    note TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (income_source_id, through_on)
);

-- ---- assumptions ----

-- One number each, so each can say how sure it is.
CREATE TABLE plan_assumption (
    user_id BIGINT NOT NULL REFERENCES users(id),
    name VARCHAR NOT NULL CHECK (name IN (
        'flexible_monthly', 'off_the_top_percent', 'savings_target', 'savings_target_tolerance',
        'inflation_percent', 'frozen_tax_year', 'overflow_borrow_rank')),
    value NUMERIC(14, 4) NOT NULL CHECK (value >= 0),
    confidence VARCHAR NOT NULL DEFAULT 'confirmed' CHECK (confidence IN ('confirmed', 'assumed', 'rough')),
    note TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, name)
);

-- Corrections to the ported model that this user has switched off. The rest are on.
CREATE TABLE plan_correction_off (
    user_id BIGINT NOT NULL REFERENCES users(id),
    name VARCHAR NOT NULL CHECK (name IN (
        'pay_goal_shortfalls', 'running_costs_are_spending', 'index_tax_tables', 'deduct_enhanced_cpp',
        'claim_employment_amount', 'cpp_by_payroll_formula', 'inflate_running_costs',
        'inflate_keep_targets', 'published_tax_tables')),
    PRIMARY KEY (user_id, name)
);

-- A NULL category is everything that has no rise of its own.
CREATE TABLE spending_rise (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    category_id BIGINT REFERENCES category(id),
    anniversary_month SMALLINT NOT NULL CHECK (anniversary_month BETWEEN 1 AND 12),
    first_year INTEGER NOT NULL CHECK (first_year BETWEEN 2000 AND 2200) -- of the first rise
);
CREATE UNIQUE INDEX idx_spending_rise_category ON spending_rise(user_id, COALESCE(category_id, 0));

CREATE TABLE spending_rise_rate (
    spending_rise_id BIGINT NOT NULL REFERENCES spending_rise(id) ON DELETE CASCADE,
    from_year INTEGER NOT NULL CHECK (from_year BETWEEN 2000 AND 2200),
    percent NUMERIC(6, 3) NOT NULL CHECK (percent BETWEEN -50 AND 100),
    confidence VARCHAR NOT NULL DEFAULT 'assumed' CHECK (confidence IN ('confirmed', 'assumed', 'rough')),
    note TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (spending_rise_id, from_year)
);

-- Contribution room left in the tax-sheltered account on a date.
CREATE TABLE registered_room (
    user_id BIGINT NOT NULL REFERENCES users(id),
    as_of DATE NOT NULL,
    amount NUMERIC(12, 2) NOT NULL,
    withdrawn_this_year NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (withdrawn_this_year >= 0),
    confidence VARCHAR NOT NULL DEFAULT 'confirmed' CHECK (confidence IN ('confirmed', 'assumed', 'rough')),
    note TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (user_id, as_of)
);

CREATE TABLE registered_limit (
    user_id BIGINT NOT NULL REFERENCES users(id),
    year INTEGER NOT NULL CHECK (year BETWEEN 2000 AND 2200),
    amount NUMERIC(12, 2) NOT NULL CHECK (amount >= 0),
    confidence VARCHAR NOT NULL DEFAULT 'confirmed' CHECK (confidence IN ('confirmed', 'assumed', 'rough')),
    note TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (user_id, year)
);

CREATE TABLE yearly_refund (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    name VARCHAR NOT NULL CHECK (name <> ''),
    month SMALLINT NOT NULL CHECK (month BETWEEN 1 AND 12),
    amount NUMERIC(12, 2) NOT NULL CHECK (amount >= 0),
    -- Shrinks with the second income's gross last year, to zero here.
    phase_out NUMERIC(12, 2) CHECK (phase_out > 0),
    confidence VARCHAR NOT NULL DEFAULT 'assumed' CHECK (confidence IN ('confirmed', 'assumed', 'rough')),
    note TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX idx_yearly_refund_name ON yearly_refund(user_id, lower(name));

-- ---- scenarios and snapshots ----

-- changes is a JSON array of forecast changes, goals and costs named by id.
CREATE TABLE scenario (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    name VARCHAR NOT NULL CHECK (name <> ''),
    note TEXT NOT NULL DEFAULT '',
    changes JSONB NOT NULL CHECK (jsonb_typeof(changes) = 'array'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX idx_scenario_name ON scenario(user_id, lower(name));

CREATE TABLE plan_snapshot (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    name VARCHAR NOT NULL DEFAULT '',
    origin VARCHAR NOT NULL DEFAULT 'manual' CHECK (origin IN ('manual', 'monthly', 'before_change')),
    rough BOOLEAN NOT NULL DEFAULT FALSE, -- taken while the cash position needed an update
    taken_on DATE NOT NULL,
    inputs JSONB NOT NULL, -- the forecast input it was made from
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_plan_snapshot_user ON plan_snapshot(user_id, taken_on DESC, id DESC);

CREATE TABLE plan_snapshot_month (
    plan_snapshot_id BIGINT NOT NULL REFERENCES plan_snapshot(id) ON DELETE CASCADE,
    month DATE NOT NULL CHECK (EXTRACT(DAY FROM month) = 1),
    take_home NUMERIC(12, 2) NOT NULL,
    spending NUMERIC(12, 2) NOT NULL,
    chequing NUMERIC(12, 2) NOT NULL,
    saved NUMERIC(12, 2) NOT NULL, -- into goals, investing and overflow
    savings_target NUMERIC(12, 2), -- NULL when none was set
    PRIMARY KEY (plan_snapshot_id, month)
);

-- One automatic snapshot of each kind a day, or a month, is enough.
CREATE UNIQUE INDEX idx_plan_snapshot_before_change ON plan_snapshot(user_id, taken_on) WHERE origin = 'before_change';
CREATE UNIQUE INDEX idx_plan_snapshot_monthly ON plan_snapshot(user_id, (EXTRACT(YEAR FROM taken_on) * 12 + EXTRACT(MONTH FROM taken_on)))
    WHERE origin = 'monthly';

-- What the forecast said of each goal. Goals here have no foreign key: a snapshot
-- outlives them, and must not keep one from being deleted.
CREATE TABLE plan_snapshot_outcome (
    plan_snapshot_id BIGINT NOT NULL REFERENCES plan_snapshot(id) ON DELETE CASCADE,
    goal_id BIGINT NOT NULL,
    name VARCHAR NOT NULL,
    private BOOLEAN NOT NULL,
    target NUMERIC(12, 2) NOT NULL,
    funded_month DATE CHECK (EXTRACT(DAY FROM funded_month) = 1), -- NULL is not within the forecast
    spent_month DATE CHECK (EXTRACT(DAY FROM spent_month) = 1),
    shortfall NUMERIC(12, 2) NOT NULL DEFAULT 0,
    PRIMARY KEY (plan_snapshot_id, goal_id)
);

CREATE TABLE plan_snapshot_goal (
    plan_snapshot_id BIGINT NOT NULL,
    month DATE NOT NULL,
    goal_id BIGINT NOT NULL,
    balance NUMERIC(12, 2) NOT NULL,
    PRIMARY KEY (plan_snapshot_id, month, goal_id),
    FOREIGN KEY (plan_snapshot_id, month) REFERENCES plan_snapshot_month(plan_snapshot_id, month) ON DELETE CASCADE
);

-- ---- tax ----

-- Public figures, shared by everyone.
CREATE TABLE tax_year (
    year INTEGER PRIMARY KEY,
    cpp_rate NUMERIC(7, 5) NOT NULL,
    cpp_base_rate NUMERIC(7, 5) NOT NULL, -- the part credited; the rest is deducted
    cpp_exemption NUMERIC(12, 2) NOT NULL,
    cpp_maximum NUMERIC(12, 2) NOT NULL,
    ympe NUMERIC(12, 2) NOT NULL,
    cpp2_rate NUMERIC(7, 5) NOT NULL,
    cpp2_maximum NUMERIC(12, 2) NOT NULL,
    yampe NUMERIC(12, 2) NOT NULL,
    ei_rate NUMERIC(7, 5) NOT NULL,
    ei_maximum NUMERIC(12, 2) NOT NULL,
    ei_insurable NUMERIC(12, 2) NOT NULL,
    employment_amount NUMERIC(12, 2) NOT NULL,
    federal_basic_amount NUMERIC(12, 2) NOT NULL,
    provincial_basic_amount NUMERIC(12, 2) NOT NULL,
    source_url TEXT NOT NULL
);

CREATE TABLE tax_bracket (
    year INTEGER NOT NULL REFERENCES tax_year(year) ON DELETE CASCADE,
    schedule VARCHAR NOT NULL CHECK (schedule IN ('federal', 'provincial', 'surtax')),
    threshold NUMERIC(12, 2) NOT NULL, -- surtax thresholds are amounts of provincial tax
    rate NUMERIC(7, 5) NOT NULL,
    frozen BOOLEAN NOT NULL DEFAULT FALSE, -- not indexed
    PRIMARY KEY (year, schedule, threshold)
);

CREATE TABLE tax_health_premium (
    year INTEGER NOT NULL REFERENCES tax_year(year) ON DELETE CASCADE,
    over_income NUMERIC(12, 2) NOT NULL,
    base NUMERIC(12, 2) NOT NULL,
    rate NUMERIC(7, 5) NOT NULL,
    maximum NUMERIC(12, 2) NOT NULL,
    PRIMARY KEY (year, over_income)
);

-- Ontario. CRA T4127 (payroll deductions formulas) and the CRA CPP, CPP2, EI
-- and indexation pages.
INSERT INTO tax_year VALUES
    (2026, 0.0595, 0.0495, 3500, 4230.45, 74600, 0.04, 416, 85000, 0.0163, 1123.07, 68900, 1501, 16452, 12989,
     'https://www.canada.ca/en/revenue-agency/services/forms-publications/payroll/t4127-payroll-deductions-formulas.html'),
    (2027, 0.0575, 0.0475, 3500, 4209.00, 76700, 0.04, 428, 87400, 0.0164, 1161.12, 70800, 1540, 16879, 13261,
     'https://www.canada.ca/en/revenue-agency/services/forms-publications/payroll/t4127-payroll-deductions-formulas/t4127-jan/t4127-jan-payroll-deductions-formulas-computer-programs.html');

INSERT INTO tax_bracket (year, schedule, threshold, rate, frozen) VALUES
    (2026, 'federal', 0, 0.14, FALSE), (2026, 'federal', 58523, 0.205, FALSE), (2026, 'federal', 117045, 0.26, FALSE),
    (2026, 'federal', 181440, 0.29, FALSE), (2026, 'federal', 258482, 0.33, FALSE),
    (2026, 'provincial', 0, 0.0505, FALSE), (2026, 'provincial', 53891, 0.0915, FALSE), (2026, 'provincial', 107785, 0.1116, FALSE),
    (2026, 'provincial', 150000, 0.1216, TRUE), (2026, 'provincial', 220000, 0.1316, TRUE),
    (2026, 'surtax', 5818, 0.20, FALSE), (2026, 'surtax', 7446, 0.36, FALSE),
    (2027, 'federal', 0, 0.14, FALSE), (2027, 'federal', 60044, 0.205, FALSE), (2027, 'federal', 120088, 0.26, FALSE),
    (2027, 'federal', 186157, 0.29, FALSE), (2027, 'federal', 265203, 0.33, FALSE),
    (2027, 'provincial', 0, 0.0505, FALSE), (2027, 'provincial', 55023, 0.0915, FALSE), (2027, 'provincial', 110049, 0.1116, FALSE),
    (2027, 'provincial', 150000, 0.1216, TRUE), (2027, 'provincial', 220000, 0.1316, TRUE),
    (2027, 'surtax', 5940, 0.20, FALSE), (2027, 'surtax', 7603, 0.36, FALSE);

-- The Ontario Health Premium bands are not indexed.
INSERT INTO tax_health_premium (year, over_income, base, rate, maximum)
SELECT year, over_income, base, rate, maximum
FROM (VALUES (2026), (2027)) AS y(year)
CROSS JOIN (VALUES (20000, 0, 0.06, 300), (36000, 300, 0.06, 450), (48000, 450, 0.25, 600),
                   (72000, 600, 0.25, 750), (200000, 750, 0.25, 900)) AS band(over_income, base, rate, maximum);

-- migrate:down
SET search_path TO transactions, public;

DROP TABLE IF EXISTS tax_health_premium;
DROP TABLE IF EXISTS tax_bracket;
DROP TABLE IF EXISTS tax_year;
DROP TABLE IF EXISTS plan_snapshot_outcome;
DROP TABLE IF EXISTS plan_snapshot_goal;
DROP TABLE IF EXISTS plan_snapshot_month;
DROP TABLE IF EXISTS plan_snapshot;
DROP TABLE IF EXISTS scenario;
DROP TABLE IF EXISTS yearly_refund;
DROP TABLE IF EXISTS registered_limit;
DROP TABLE IF EXISTS registered_room;
DROP TABLE IF EXISTS spending_rise_rate;
DROP TABLE IF EXISTS spending_rise;
DROP TABLE IF EXISTS plan_correction_off;
DROP TABLE IF EXISTS plan_assumption;
DROP TABLE IF EXISTS payroll_year_to_date;
DROP TABLE IF EXISTS pay_deduction;
DROP TABLE IF EXISTS match_tier;
DROP TABLE IF EXISTS salary_rate;
DROP TABLE IF EXISTS payroll;
DROP TABLE IF EXISTS goal_prerequisite;
DROP TABLE IF EXISTS goal_follow_cost;
DROP TABLE IF EXISTS goal_earmark;
DROP TABLE IF EXISTS goal_part;
DROP TABLE IF EXISTS goal;
