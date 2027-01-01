\restrict dbmate

-- Dumped from database version 18.7
-- Dumped by pg_dump version 18.7

SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET transaction_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Name: transactions; Type: SCHEMA; Schema: -; Owner: -
--

CREATE SCHEMA transactions;


--
-- Name: budget_change_is_append_only(); Type: FUNCTION; Schema: transactions; Owner: -
--

CREATE FUNCTION transactions.budget_change_is_append_only() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    RAISE EXCEPTION 'budget_change is append only' USING ERRCODE = 'restrict_violation';
END $$;


--
-- Name: cash_history_is_append_only(); Type: FUNCTION; Schema: transactions; Owner: -
--

CREATE FUNCTION transactions.cash_history_is_append_only() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    RAISE EXCEPTION '% is append only', TG_TABLE_NAME USING ERRCODE = 'restrict_violation';
END $$;


SET default_tablespace = '';

SET default_table_access_method = heap;

--
-- Name: account; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.account (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    name character varying NOT NULL,
    kind character varying NOT NULL,
    parent_account_id bigint,
    payment_day smallint,
    closed_on date,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT account_check CHECK ((((kind)::text = 'card'::text) = (payment_day IS NOT NULL))),
    CONSTRAINT account_check1 CHECK ((((kind)::text = 'pocket'::text) = (parent_account_id IS NOT NULL))),
    CONSTRAINT account_check2 CHECK ((parent_account_id <> id)),
    CONSTRAINT account_kind_check CHECK (((kind)::text = ANY ((ARRAY['chequing'::character varying, 'card'::character varying, 'savings'::character varying, 'investment'::character varying, 'pocket'::character varying])::text[]))),
    CONSTRAINT account_name_check CHECK (((name)::text <> ''::text)),
    CONSTRAINT account_payment_day_check CHECK (((payment_day >= 1) AND (payment_day <= 31)))
);


--
-- Name: account_adjustment; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.account_adjustment (
    account_reading_id bigint NOT NULL,
    amount numeric(12,2) NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT account_adjustment_amount_check CHECK ((amount <> (0)::numeric))
);


--
-- Name: account_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.account ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.account_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: account_reading; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.account_reading (
    id bigint NOT NULL,
    account_id bigint NOT NULL,
    kind character varying NOT NULL,
    amount numeric(12,2) NOT NULL,
    as_of timestamp with time zone NOT NULL,
    source character varying DEFAULT 'manual'::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT account_reading_kind_check CHECK (((kind)::text = ANY ((ARRAY['opening'::character varying, 'check'::character varying, 'value'::character varying])::text[]))),
    CONSTRAINT account_reading_source_check CHECK (((source)::text = ANY ((ARRAY['manual'::character varying, 'import'::character varying])::text[])))
);


--
-- Name: account_reading_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.account_reading ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.account_reading_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: account_transfer; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.account_transfer (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    from_account_id bigint NOT NULL,
    to_account_id bigint NOT NULL,
    amount numeric(12,2) NOT NULL,
    transferred_at timestamp with time zone NOT NULL,
    notes text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT account_transfer_amount_check CHECK ((amount > (0)::numeric)),
    CONSTRAINT account_transfer_check CHECK ((from_account_id <> to_account_id))
);


--
-- Name: account_transfer_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.account_transfer ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.account_transfer_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: budget; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.budget (
    id bigint NOT NULL,
    user_id bigint,
    household_id bigint,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    period_start date NOT NULL,
    period_end date NOT NULL,
    source_budget_id bigint,
    CONSTRAINT chk_budget_exactly_one_owner CHECK ((((household_id IS NOT NULL) AND (user_id IS NULL)) OR ((household_id IS NULL) AND (user_id IS NOT NULL)))),
    CONSTRAINT chk_budget_valid_period CHECK ((period_end >= period_start))
);


--
-- Name: TABLE budget; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON TABLE transactions.budget IS 'Defines a financial plan, which can be assigned to either an individual or a household.';


--
-- Name: COLUMN budget.id; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.budget.id IS 'Internal unique identifier for the budget.';


--
-- Name: COLUMN budget.user_id; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.budget.user_id IS 'Optional reference to a specific user for personal budgets.';


--
-- Name: COLUMN budget.household_id; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.budget.household_id IS 'Optional reference to a household for shared group budgets.';


--
-- Name: budget_change; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.budget_change (
    id bigint NOT NULL,
    budget_id bigint NOT NULL,
    kind character varying NOT NULL,
    before_lines jsonb NOT NULL,
    after_lines jsonb NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    actor text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT budget_change_check CHECK ((((kind)::text <> 'move'::text) OR (btrim(reason) <> ''::text))),
    CONSTRAINT budget_change_kind_check CHECK (((kind)::text = ANY ((ARRAY['move'::character varying, 'line_added'::character varying, 'line_updated'::character varying, 'line_deleted'::character varying, 'recurring'::character varying])::text[])))
);


--
-- Name: budget_change_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.budget_change ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.budget_change_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: budget_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.budget ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.budget_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: budget_line; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.budget_line (
    id bigint NOT NULL,
    budget_id bigint NOT NULL,
    name character varying NOT NULL,
    allocation_amount numeric(12,2) NOT NULL,
    sort_order integer NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    recurring_amount numeric(12,2) DEFAULT 0 NOT NULL,
    CONSTRAINT budget_line_allocation_amount_check CHECK ((allocation_amount >= (0)::numeric)),
    CONSTRAINT budget_line_recurring_amount_check CHECK (((recurring_amount >= (0)::numeric) AND (recurring_amount <= allocation_amount)))
);


--
-- Name: budget_line_category; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.budget_line_category (
    budget_id bigint NOT NULL,
    budget_line_id bigint NOT NULL,
    category_id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP
);


--
-- Name: budget_line_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.budget_line ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.budget_line_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: cash_settings; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.cash_settings (
    user_id bigint NOT NULL,
    cushion numeric(12,2) DEFAULT 0 NOT NULL,
    horizon_days integer DEFAULT 14 NOT NULL,
    max_age_days integer DEFAULT 3 NOT NULL,
    check_days integer DEFAULT 14 NOT NULL,
    save_from_months integer DEFAULT 3 NOT NULL,
    save_min_amount numeric(12,2) DEFAULT 100 NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT cash_settings_check_days_check CHECK ((check_days >= 1)),
    CONSTRAINT cash_settings_cushion_check CHECK ((cushion >= (0)::numeric)),
    CONSTRAINT cash_settings_horizon_days_check CHECK (((horizon_days >= 0) AND (horizon_days <= 366))),
    CONSTRAINT cash_settings_max_age_days_check CHECK ((max_age_days >= 0)),
    CONSTRAINT cash_settings_save_from_months_check CHECK (((save_from_months >= 1) AND (save_from_months <= 120))),
    CONSTRAINT cash_settings_save_min_amount_check CHECK ((save_min_amount >= (0)::numeric))
);


--
-- Name: category; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.category (
    id bigint NOT NULL,
    code character varying NOT NULL,
    name character varying NOT NULL,
    description text,
    is_active boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP
);


--
-- Name: category_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.category ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.category_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: household; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.household (
    id bigint NOT NULL,
    name character varying NOT NULL,
    guild_id character varying NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP
);


--
-- Name: TABLE household; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON TABLE transactions.household IS 'Groups users together into a shared financial unit, linked to a Discord server.';


--
-- Name: COLUMN household.id; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.household.id IS 'Internal unique identifier for the household.';


--
-- Name: COLUMN household.name; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.household.name IS 'A unique human-readable name for the household group.';


--
-- Name: COLUMN household.guild_id; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.household.guild_id IS 'The Discord Guild (server) ID associated with this household.';


--
-- Name: COLUMN household.created_at; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.household.created_at IS 'Timestamp when the household was established.';


--
-- Name: COLUMN household.updated_at; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.household.updated_at IS 'Timestamp of the last update to household metadata.';


--
-- Name: household_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.household ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.household_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: household_user; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.household_user (
    household_id bigint NOT NULL,
    user_id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP
);


--
-- Name: TABLE household_user; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON TABLE transactions.household_user IS 'A join table representing the many-to-many relationship between users and households.';


--
-- Name: COLUMN household_user.household_id; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.household_user.household_id IS 'Reference to the household.';


--
-- Name: COLUMN household_user.user_id; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.household_user.user_id IS 'Reference to the user.';


--
-- Name: COLUMN household_user.created_at; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.household_user.created_at IS 'Timestamp when the user joined the household.';


--
-- Name: COLUMN household_user.updated_at; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.household_user.updated_at IS 'Timestamp of the last change to this membership record.';


--
-- Name: income_source; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.income_source (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    name character varying NOT NULL,
    frequency character varying NOT NULL,
    anchor_on date NOT NULL,
    second_day smallint,
    fixed_net numeric(12,2),
    ends_on date,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT income_source_check CHECK ((((frequency)::text = 'semimonthly'::text) = (second_day IS NOT NULL))),
    CONSTRAINT income_source_fixed_net_check CHECK ((fixed_net > (0)::numeric)),
    CONSTRAINT income_source_frequency_check CHECK (((frequency)::text = ANY ((ARRAY['weekly'::character varying, 'biweekly'::character varying, 'semimonthly'::character varying, 'monthly'::character varying])::text[]))),
    CONSTRAINT income_source_name_check CHECK (((name)::text <> ''::text)),
    CONSTRAINT income_source_second_day_check CHECK (((second_day >= 1) AND (second_day <= 31)))
);


--
-- Name: income_source_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.income_source ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.income_source_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: llm_message; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.llm_message (
    id bigint NOT NULL,
    session_id bigint NOT NULL,
    parent_id bigint,
    role character varying NOT NULL,
    contents jsonb NOT NULL,
    user_id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP
);


--
-- Name: llm_message_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.llm_message ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.llm_message_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: llm_session; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.llm_session (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    source_id character varying NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP
);


--
-- Name: llm_session_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.llm_session ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.llm_session_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: match_tier; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.match_tier (
    income_source_id bigint NOT NULL,
    up_to_percent numeric(5,2) NOT NULL,
    rate numeric(6,4) NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT match_tier_rate_check CHECK ((rate >= (0)::numeric)),
    CONSTRAINT match_tier_up_to_percent_check CHECK (((up_to_percent > (0)::numeric) AND (up_to_percent <= (100)::numeric)))
);


--
-- Name: pay_deduction; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.pay_deduction (
    income_source_id bigint NOT NULL,
    name character varying NOT NULL,
    per_pay numeric(12,2) NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT pay_deduction_name_check CHECK (((name)::text <> ''::text)),
    CONSTRAINT pay_deduction_per_pay_check CHECK ((per_pay >= (0)::numeric))
);


--
-- Name: paycheque; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.paycheque (
    id bigint NOT NULL,
    income_source_id bigint NOT NULL,
    pay_on date NOT NULL,
    origin character varying NOT NULL,
    expected_amount numeric(12,2),
    gross_amount numeric(12,2),
    received_at timestamp with time zone,
    received_amount numeric(12,2),
    waiting_as_of timestamp with time zone,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT paycheque_check CHECK (((received_at IS NULL) = (received_amount IS NULL))),
    CONSTRAINT paycheque_check1 CHECK (((waiting_as_of IS NULL) OR (received_at IS NULL))),
    CONSTRAINT paycheque_check2 CHECK (((gross_amount IS NULL) OR (received_at IS NOT NULL))),
    CONSTRAINT paycheque_expected_amount_check CHECK ((expected_amount >= (0)::numeric)),
    CONSTRAINT paycheque_gross_amount_check CHECK ((gross_amount >= (0)::numeric)),
    CONSTRAINT paycheque_origin_check CHECK (((origin)::text = ANY ((ARRAY['schedule'::character varying, 'manual'::character varying])::text[]))),
    CONSTRAINT paycheque_received_amount_check CHECK ((received_amount >= (0)::numeric))
);


--
-- Name: paycheque_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.paycheque ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.paycheque_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: payroll; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.payroll (
    income_source_id bigint NOT NULL,
    retirement_percent numeric(5,2) DEFAULT 0 NOT NULL,
    retirement_from date,
    tax_at_source boolean DEFAULT false NOT NULL,
    withholding_scale numeric(8,6) DEFAULT 1 NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT payroll_retirement_from_check CHECK ((EXTRACT(day FROM retirement_from) = (1)::numeric)),
    CONSTRAINT payroll_retirement_percent_check CHECK (((retirement_percent >= (0)::numeric) AND (retirement_percent <= (100)::numeric))),
    CONSTRAINT payroll_withholding_scale_check CHECK ((withholding_scale > (0)::numeric))
);


--
-- Name: planned_cost; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.planned_cost (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    name character varying NOT NULL,
    kind character varying DEFAULT 'one_off'::character varying NOT NULL,
    amount numeric(12,2) NOT NULL,
    varies boolean DEFAULT false NOT NULL,
    first_due_on date NOT NULL,
    every_count integer,
    every_unit character varying,
    save_up boolean,
    save_from date,
    save_due_on date,
    save_spread_from date,
    save_spread_base numeric(12,2),
    save_paused_from date,
    save_paused_until date,
    ends_on date,
    category_id bigint,
    household_id bigint,
    paid_from_account_id bigint,
    budget_month_offset smallint DEFAULT 0 NOT NULL,
    notes text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT planned_cost_amount_check CHECK ((amount > (0)::numeric)),
    CONSTRAINT planned_cost_budget_month_offset_check CHECK ((budget_month_offset = ANY (ARRAY[0, 1]))),
    CONSTRAINT planned_cost_check CHECK (((category_id IS NOT NULL) OR ((household_id IS NULL) AND (budget_month_offset = 0)))),
    CONSTRAINT planned_cost_check1 CHECK ((((kind)::text = 'one_off'::text) = (every_count IS NULL))),
    CONSTRAINT planned_cost_check2 CHECK (((every_count IS NULL) = (every_unit IS NULL))),
    CONSTRAINT planned_cost_check3 CHECK (((save_from IS NULL) OR (save_up IS NOT FALSE))),
    CONSTRAINT planned_cost_check4 CHECK (((save_spread_from IS NULL) = (save_spread_base IS NULL))),
    CONSTRAINT planned_cost_check5 CHECK (((save_due_on IS NULL) = ((save_spread_from IS NULL) AND (save_paused_from IS NULL)))),
    CONSTRAINT planned_cost_check6 CHECK ((((save_paused_from IS NULL) = (save_paused_until IS NULL)) AND (save_paused_from < save_paused_until))),
    CONSTRAINT planned_cost_every_count_check CHECK (((every_count >= 1) AND (every_count <= 120))),
    CONSTRAINT planned_cost_every_unit_check CHECK (((every_unit)::text = ANY ((ARRAY['week'::character varying, 'month'::character varying, 'year'::character varying])::text[]))),
    CONSTRAINT planned_cost_kind_check CHECK (((kind)::text = ANY ((ARRAY['one_off'::character varying, 'bill'::character varying, 'subscription'::character varying])::text[]))),
    CONSTRAINT planned_cost_name_check CHECK (((name)::text <> ''::text)),
    CONSTRAINT planned_cost_save_from_check CHECK ((EXTRACT(day FROM save_from) = (1)::numeric)),
    CONSTRAINT planned_cost_save_paused_from_check CHECK ((EXTRACT(day FROM save_paused_from) = (1)::numeric)),
    CONSTRAINT planned_cost_save_paused_until_check CHECK ((EXTRACT(day FROM save_paused_until) = (1)::numeric)),
    CONSTRAINT planned_cost_save_spread_base_check CHECK ((save_spread_base >= (0)::numeric)),
    CONSTRAINT planned_cost_save_spread_from_check CHECK ((EXTRACT(day FROM save_spread_from) = (1)::numeric))
);


--
-- Name: planned_cost_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.planned_cost ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.planned_cost_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: planned_cost_occurrence; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.planned_cost_occurrence (
    planned_cost_id bigint NOT NULL,
    due_on date NOT NULL,
    moved_to date,
    amount numeric(12,2),
    status character varying NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT planned_cost_occurrence_amount_check CHECK ((amount > (0)::numeric)),
    CONSTRAINT planned_cost_occurrence_status_check CHECK (((status)::text = ANY ((ARRAY['expected'::character varying, 'open'::character varying, 'paid'::character varying, 'skipped'::character varying])::text[])))
);


--
-- Name: planned_cost_payment; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.planned_cost_payment (
    transaction_id bigint NOT NULL,
    planned_cost_id bigint NOT NULL,
    due_on date NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: planned_cost_price; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.planned_cost_price (
    planned_cost_id bigint NOT NULL,
    starts_on date NOT NULL,
    amount numeric(12,2) NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT planned_cost_price_amount_check CHECK ((amount > (0)::numeric))
);


--
-- Name: planned_cost_statement_name; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.planned_cost_statement_name (
    planned_cost_id bigint NOT NULL,
    name character varying NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT planned_cost_statement_name_name_check CHECK (((name)::text <> ''::text))
);


--
-- Name: planned_cost_unlinked; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.planned_cost_unlinked (
    planned_cost_id bigint NOT NULL,
    transaction_id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: salary_rate; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.salary_rate (
    income_source_id bigint NOT NULL,
    effective_on date NOT NULL,
    annual numeric(12,2) NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT salary_rate_annual_check CHECK ((annual > (0)::numeric))
);


--
-- Name: schema_migrations; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.schema_migrations (
    version character varying NOT NULL
);


--
-- Name: transaction; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.transaction (
    id bigint NOT NULL,
    amount real NOT NULL,
    author_id bigint NOT NULL,
    description character varying,
    transaction_date timestamp with time zone NOT NULL,
    transaction_id character varying NOT NULL,
    household_id bigint,
    notes text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    deleted_at timestamp with time zone,
    deleted_by_user_id bigint,
    delete_reason text,
    category_id bigint,
    account_id bigint
);


--
-- Name: TABLE transaction; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON TABLE transactions.transaction IS 'Records individual financial movements including amount, author, and categorization.';


--
-- Name: COLUMN transaction.id; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.transaction.id IS 'Internal unique identifier for the transaction.';


--
-- Name: COLUMN transaction.amount; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.transaction.amount IS 'The numerical value of the transaction. If positive, it indicates an expense; if negative, income.';


--
-- Name: COLUMN transaction.author_id; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.transaction.author_id IS 'The user who created or is responsible for the transaction.';


--
-- Name: COLUMN transaction.description; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.transaction.description IS 'A short summary of the transaction purpose.';


--
-- Name: COLUMN transaction.transaction_date; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.transaction.transaction_date IS 'The actual date and time the financial event occurred.';


--
-- Name: COLUMN transaction.transaction_id; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.transaction.transaction_id IS 'A unique hash or external identifier to prevent duplicate entries.';


--
-- Name: COLUMN transaction.household_id; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.transaction.household_id IS 'The household context in which this transaction took place.';


--
-- Name: COLUMN transaction.notes; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.transaction.notes IS 'Extended details or commentary regarding the transaction.';


--
-- Name: transaction_checkpoint; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.transaction_checkpoint (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    complete_through date NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: transaction_checkpoint_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.transaction_checkpoint ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.transaction_checkpoint_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: transaction_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.transaction ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.transaction_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: users; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.users (
    id bigint NOT NULL,
    discord_id character varying,
    name character varying NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    telegram_id character varying,
    phone_number character varying,
    whatsapp_id character varying
);


--
-- Name: TABLE users; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON TABLE transactions.users IS 'Stores identity information for individuals linked to Discord accounts.';


--
-- Name: COLUMN users.id; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.users.id IS 'Internal unique identifier for the user.';


--
-- Name: COLUMN users.discord_id; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.users.discord_id IS 'The unique ID provided by the Discord API.';


--
-- Name: COLUMN users.name; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.users.name IS 'The display name or username of the Discord user.';


--
-- Name: COLUMN users.created_at; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.users.created_at IS 'Timestamp when the user record was first created.';


--
-- Name: COLUMN users.updated_at; Type: COMMENT; Schema: transactions; Owner: -
--

COMMENT ON COLUMN transactions.users.updated_at IS 'Timestamp of the most recent modification to the user record.';


--
-- Name: users_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.users ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.users_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: account_adjustment account_adjustment_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.account_adjustment
    ADD CONSTRAINT account_adjustment_pkey PRIMARY KEY (account_reading_id);


--
-- Name: account account_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.account
    ADD CONSTRAINT account_pkey PRIMARY KEY (id);


--
-- Name: account_reading account_reading_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.account_reading
    ADD CONSTRAINT account_reading_pkey PRIMARY KEY (id);


--
-- Name: account_transfer account_transfer_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.account_transfer
    ADD CONSTRAINT account_transfer_pkey PRIMARY KEY (id);


--
-- Name: account account_user_id_id_key; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.account
    ADD CONSTRAINT account_user_id_id_key UNIQUE (user_id, id);


--
-- Name: budget_change budget_change_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.budget_change
    ADD CONSTRAINT budget_change_pkey PRIMARY KEY (id);


--
-- Name: budget_line budget_line_budget_id_id_key; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.budget_line
    ADD CONSTRAINT budget_line_budget_id_id_key UNIQUE (budget_id, id);


--
-- Name: budget_line budget_line_budget_id_sort_order_key; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.budget_line
    ADD CONSTRAINT budget_line_budget_id_sort_order_key UNIQUE (budget_id, sort_order);


--
-- Name: budget_line_category budget_line_category_budget_id_category_id_key; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.budget_line_category
    ADD CONSTRAINT budget_line_category_budget_id_category_id_key UNIQUE (budget_id, category_id);


--
-- Name: budget_line_category budget_line_category_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.budget_line_category
    ADD CONSTRAINT budget_line_category_pkey PRIMARY KEY (budget_line_id, category_id);


--
-- Name: budget_line budget_line_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.budget_line
    ADD CONSTRAINT budget_line_pkey PRIMARY KEY (id);


--
-- Name: budget budget_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.budget
    ADD CONSTRAINT budget_pkey PRIMARY KEY (id);


--
-- Name: cash_settings cash_settings_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.cash_settings
    ADD CONSTRAINT cash_settings_pkey PRIMARY KEY (user_id);


--
-- Name: category category_code_key; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.category
    ADD CONSTRAINT category_code_key UNIQUE (code);


--
-- Name: category category_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.category
    ADD CONSTRAINT category_pkey PRIMARY KEY (id);


--
-- Name: household household_guild_id_key; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.household
    ADD CONSTRAINT household_guild_id_key UNIQUE (guild_id);


--
-- Name: household household_name_key; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.household
    ADD CONSTRAINT household_name_key UNIQUE (name);


--
-- Name: household household_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.household
    ADD CONSTRAINT household_pkey PRIMARY KEY (id);


--
-- Name: household_user household_user_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.household_user
    ADD CONSTRAINT household_user_pkey PRIMARY KEY (household_id, user_id);


--
-- Name: income_source income_source_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.income_source
    ADD CONSTRAINT income_source_pkey PRIMARY KEY (id);


--
-- Name: llm_message llm_message_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.llm_message
    ADD CONSTRAINT llm_message_pkey PRIMARY KEY (id);


--
-- Name: llm_session llm_session_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.llm_session
    ADD CONSTRAINT llm_session_pkey PRIMARY KEY (id);


--
-- Name: match_tier match_tier_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.match_tier
    ADD CONSTRAINT match_tier_pkey PRIMARY KEY (income_source_id, up_to_percent);


--
-- Name: pay_deduction pay_deduction_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.pay_deduction
    ADD CONSTRAINT pay_deduction_pkey PRIMARY KEY (income_source_id, name);


--
-- Name: paycheque paycheque_income_source_id_pay_on_key; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.paycheque
    ADD CONSTRAINT paycheque_income_source_id_pay_on_key UNIQUE (income_source_id, pay_on);


--
-- Name: paycheque paycheque_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.paycheque
    ADD CONSTRAINT paycheque_pkey PRIMARY KEY (id);


--
-- Name: payroll payroll_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.payroll
    ADD CONSTRAINT payroll_pkey PRIMARY KEY (income_source_id);


--
-- Name: planned_cost_occurrence planned_cost_occurrence_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_occurrence
    ADD CONSTRAINT planned_cost_occurrence_pkey PRIMARY KEY (planned_cost_id, due_on);


--
-- Name: planned_cost_payment planned_cost_payment_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_payment
    ADD CONSTRAINT planned_cost_payment_pkey PRIMARY KEY (transaction_id);


--
-- Name: planned_cost planned_cost_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost
    ADD CONSTRAINT planned_cost_pkey PRIMARY KEY (id);


--
-- Name: planned_cost_price planned_cost_price_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_price
    ADD CONSTRAINT planned_cost_price_pkey PRIMARY KEY (planned_cost_id, starts_on);


--
-- Name: planned_cost_statement_name planned_cost_statement_name_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_statement_name
    ADD CONSTRAINT planned_cost_statement_name_pkey PRIMARY KEY (planned_cost_id, name);


--
-- Name: planned_cost_unlinked planned_cost_unlinked_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_unlinked
    ADD CONSTRAINT planned_cost_unlinked_pkey PRIMARY KEY (planned_cost_id, transaction_id);


--
-- Name: salary_rate salary_rate_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.salary_rate
    ADD CONSTRAINT salary_rate_pkey PRIMARY KEY (income_source_id, effective_on);


--
-- Name: schema_migrations schema_migrations_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.schema_migrations
    ADD CONSTRAINT schema_migrations_pkey PRIMARY KEY (version);


--
-- Name: transaction_checkpoint transaction_checkpoint_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.transaction_checkpoint
    ADD CONSTRAINT transaction_checkpoint_pkey PRIMARY KEY (id);


--
-- Name: transaction transaction_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.transaction
    ADD CONSTRAINT transaction_pkey PRIMARY KEY (id);


--
-- Name: transaction transaction_transaction_id_key; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.transaction
    ADD CONSTRAINT transaction_transaction_id_key UNIQUE (transaction_id);


--
-- Name: users users_discord_id_key; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.users
    ADD CONSTRAINT users_discord_id_key UNIQUE (discord_id);


--
-- Name: users users_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);


--
-- Name: idx_account_name; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_account_name ON transactions.account USING btree (user_id, lower((name)::text));


--
-- Name: idx_account_one_open_chequing; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_account_one_open_chequing ON transactions.account USING btree (user_id) WHERE (((kind)::text = 'chequing'::text) AND (closed_on IS NULL));


--
-- Name: idx_account_reading_latest; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_account_reading_latest ON transactions.account_reading USING btree (account_id, as_of DESC, id DESC);


--
-- Name: idx_account_reading_one_opening; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_account_reading_one_opening ON transactions.account_reading USING btree (account_id) WHERE ((kind)::text = 'opening'::text);


--
-- Name: idx_account_transfer_user; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_account_transfer_user ON transactions.account_transfer USING btree (user_id, transferred_at DESC, id DESC);


--
-- Name: idx_budget_change_budget; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_budget_change_budget ON transactions.budget_change USING btree (budget_id, id DESC);


--
-- Name: idx_budget_household_period; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_budget_household_period ON transactions.budget USING btree (household_id, period_start, period_end) WHERE (household_id IS NOT NULL);


--
-- Name: idx_budget_household_period_start; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_budget_household_period_start ON transactions.budget USING btree (household_id, period_start) WHERE (household_id IS NOT NULL);


--
-- Name: idx_budget_line_budget_id; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_budget_line_budget_id ON transactions.budget_line USING btree (budget_id);


--
-- Name: idx_budget_line_category_budget_id; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_budget_line_category_budget_id ON transactions.budget_line_category USING btree (budget_id);


--
-- Name: idx_budget_line_category_category_id; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_budget_line_category_category_id ON transactions.budget_line_category USING btree (category_id);


--
-- Name: idx_budget_user_period; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_budget_user_period ON transactions.budget USING btree (user_id, period_start, period_end) WHERE (user_id IS NOT NULL);


--
-- Name: idx_budget_user_period_start; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_budget_user_period_start ON transactions.budget USING btree (user_id, period_start) WHERE (user_id IS NOT NULL);


--
-- Name: idx_category_code; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_category_code ON transactions.category USING btree (code);


--
-- Name: idx_category_is_active; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_category_is_active ON transactions.category USING btree (is_active);


--
-- Name: idx_household_guild_id; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_household_guild_id ON transactions.household USING btree (guild_id);


--
-- Name: idx_household_user_household_id; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_household_user_household_id ON transactions.household_user USING btree (household_id);


--
-- Name: idx_household_user_user_id; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_household_user_user_id ON transactions.household_user USING btree (user_id);


--
-- Name: idx_income_source_open_name; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_income_source_open_name ON transactions.income_source USING btree (user_id, lower((name)::text)) WHERE (ends_on IS NULL);


--
-- Name: idx_llm_message_created_at; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_llm_message_created_at ON transactions.llm_message USING btree (created_at);


--
-- Name: idx_llm_message_session_id; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_llm_message_session_id ON transactions.llm_message USING btree (session_id);


--
-- Name: idx_llm_session_source_id; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_llm_session_source_id ON transactions.llm_session USING btree (source_id);


--
-- Name: idx_llm_session_user_id; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_llm_session_user_id ON transactions.llm_session USING btree (user_id);


--
-- Name: idx_planned_cost_open_name; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_planned_cost_open_name ON transactions.planned_cost USING btree (user_id, lower((name)::text)) WHERE (ends_on IS NULL);


--
-- Name: idx_planned_cost_payment_due; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_planned_cost_payment_due ON transactions.planned_cost_payment USING btree (planned_cost_id, due_on);


--
-- Name: idx_transaction_account; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_transaction_account ON transactions.transaction USING btree (account_id) WHERE (account_id IS NOT NULL);


--
-- Name: idx_transaction_author_id; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_transaction_author_id ON transactions.transaction USING btree (author_id);


--
-- Name: idx_transaction_category_id; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_transaction_category_id ON transactions.transaction USING btree (category_id);


--
-- Name: idx_transaction_checkpoint_user; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_transaction_checkpoint_user ON transactions.transaction_checkpoint USING btree (user_id, id DESC);


--
-- Name: idx_transaction_deleted_at; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_transaction_deleted_at ON transactions.transaction USING btree (deleted_at);


--
-- Name: idx_transaction_household_id; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_transaction_household_id ON transactions.transaction USING btree (household_id);


--
-- Name: idx_users_discord_id; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_users_discord_id ON transactions.users USING btree (discord_id);


--
-- Name: idx_users_discord_id_unique_not_null; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_users_discord_id_unique_not_null ON transactions.users USING btree (discord_id) WHERE (discord_id IS NOT NULL);


--
-- Name: idx_users_phone_number_unique_not_null; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_users_phone_number_unique_not_null ON transactions.users USING btree (phone_number) WHERE (phone_number IS NOT NULL);


--
-- Name: idx_users_telegram_id_unique_not_null; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_users_telegram_id_unique_not_null ON transactions.users USING btree (telegram_id) WHERE (telegram_id IS NOT NULL);


--
-- Name: idx_users_whatsapp_id_unique_not_null; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_users_whatsapp_id_unique_not_null ON transactions.users USING btree (whatsapp_id) WHERE (whatsapp_id IS NOT NULL);


--
-- Name: account_reading account_reading_no_update; Type: TRIGGER; Schema: transactions; Owner: -
--

CREATE TRIGGER account_reading_no_update BEFORE UPDATE ON transactions.account_reading FOR EACH ROW EXECUTE FUNCTION transactions.cash_history_is_append_only();


--
-- Name: budget_change budget_change_no_rewrite; Type: TRIGGER; Schema: transactions; Owner: -
--

CREATE TRIGGER budget_change_no_rewrite BEFORE DELETE OR UPDATE ON transactions.budget_change FOR EACH ROW EXECUTE FUNCTION transactions.budget_change_is_append_only();


--
-- Name: budget_change budget_change_no_truncate; Type: TRIGGER; Schema: transactions; Owner: -
--

CREATE TRIGGER budget_change_no_truncate BEFORE TRUNCATE ON transactions.budget_change FOR EACH STATEMENT EXECUTE FUNCTION transactions.budget_change_is_append_only();


--
-- Name: transaction_checkpoint transaction_checkpoint_no_update; Type: TRIGGER; Schema: transactions; Owner: -
--

CREATE TRIGGER transaction_checkpoint_no_update BEFORE UPDATE ON transactions.transaction_checkpoint FOR EACH ROW EXECUTE FUNCTION transactions.cash_history_is_append_only();


--
-- Name: account_adjustment account_adjustment_account_reading_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.account_adjustment
    ADD CONSTRAINT account_adjustment_account_reading_id_fkey FOREIGN KEY (account_reading_id) REFERENCES transactions.account_reading(id) ON DELETE CASCADE;


--
-- Name: account_reading account_reading_account_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.account_reading
    ADD CONSTRAINT account_reading_account_id_fkey FOREIGN KEY (account_id) REFERENCES transactions.account(id) ON DELETE CASCADE;


--
-- Name: account_transfer account_transfer_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.account_transfer
    ADD CONSTRAINT account_transfer_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: account_transfer account_transfer_user_id_from_account_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.account_transfer
    ADD CONSTRAINT account_transfer_user_id_from_account_id_fkey FOREIGN KEY (user_id, from_account_id) REFERENCES transactions.account(user_id, id);


--
-- Name: account_transfer account_transfer_user_id_to_account_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.account_transfer
    ADD CONSTRAINT account_transfer_user_id_to_account_id_fkey FOREIGN KEY (user_id, to_account_id) REFERENCES transactions.account(user_id, id);


--
-- Name: account account_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.account
    ADD CONSTRAINT account_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: account account_user_id_parent_account_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.account
    ADD CONSTRAINT account_user_id_parent_account_id_fkey FOREIGN KEY (user_id, parent_account_id) REFERENCES transactions.account(user_id, id);


--
-- Name: budget budget_household_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.budget
    ADD CONSTRAINT budget_household_id_fkey FOREIGN KEY (household_id) REFERENCES transactions.household(id);


--
-- Name: budget_line budget_line_budget_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.budget_line
    ADD CONSTRAINT budget_line_budget_id_fkey FOREIGN KEY (budget_id) REFERENCES transactions.budget(id) ON DELETE CASCADE;


--
-- Name: budget_line_category budget_line_category_budget_id_budget_line_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.budget_line_category
    ADD CONSTRAINT budget_line_category_budget_id_budget_line_id_fkey FOREIGN KEY (budget_id, budget_line_id) REFERENCES transactions.budget_line(budget_id, id) ON DELETE CASCADE;


--
-- Name: budget_line_category budget_line_category_budget_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.budget_line_category
    ADD CONSTRAINT budget_line_category_budget_id_fkey FOREIGN KEY (budget_id) REFERENCES transactions.budget(id) ON DELETE CASCADE;


--
-- Name: budget_line_category budget_line_category_category_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.budget_line_category
    ADD CONSTRAINT budget_line_category_category_id_fkey FOREIGN KEY (category_id) REFERENCES transactions.category(id);


--
-- Name: budget budget_source_budget_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.budget
    ADD CONSTRAINT budget_source_budget_id_fkey FOREIGN KEY (source_budget_id) REFERENCES transactions.budget(id);


--
-- Name: budget budget_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.budget
    ADD CONSTRAINT budget_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: cash_settings cash_settings_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.cash_settings
    ADD CONSTRAINT cash_settings_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: household_user household_user_household_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.household_user
    ADD CONSTRAINT household_user_household_id_fkey FOREIGN KEY (household_id) REFERENCES transactions.household(id);


--
-- Name: household_user household_user_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.household_user
    ADD CONSTRAINT household_user_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: income_source income_source_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.income_source
    ADD CONSTRAINT income_source_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: llm_message llm_message_parent_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.llm_message
    ADD CONSTRAINT llm_message_parent_id_fkey FOREIGN KEY (parent_id) REFERENCES transactions.llm_message(id);


--
-- Name: llm_message llm_message_session_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.llm_message
    ADD CONSTRAINT llm_message_session_id_fkey FOREIGN KEY (session_id) REFERENCES transactions.llm_session(id);


--
-- Name: llm_message llm_message_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.llm_message
    ADD CONSTRAINT llm_message_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: llm_session llm_session_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.llm_session
    ADD CONSTRAINT llm_session_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: match_tier match_tier_income_source_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.match_tier
    ADD CONSTRAINT match_tier_income_source_id_fkey FOREIGN KEY (income_source_id) REFERENCES transactions.payroll(income_source_id) ON DELETE CASCADE;


--
-- Name: pay_deduction pay_deduction_income_source_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.pay_deduction
    ADD CONSTRAINT pay_deduction_income_source_id_fkey FOREIGN KEY (income_source_id) REFERENCES transactions.payroll(income_source_id) ON DELETE CASCADE;


--
-- Name: paycheque paycheque_income_source_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.paycheque
    ADD CONSTRAINT paycheque_income_source_id_fkey FOREIGN KEY (income_source_id) REFERENCES transactions.income_source(id) ON DELETE CASCADE;


--
-- Name: payroll payroll_income_source_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.payroll
    ADD CONSTRAINT payroll_income_source_id_fkey FOREIGN KEY (income_source_id) REFERENCES transactions.income_source(id) ON DELETE CASCADE;


--
-- Name: planned_cost planned_cost_category_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost
    ADD CONSTRAINT planned_cost_category_id_fkey FOREIGN KEY (category_id) REFERENCES transactions.category(id);


--
-- Name: planned_cost planned_cost_household_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost
    ADD CONSTRAINT planned_cost_household_id_fkey FOREIGN KEY (household_id) REFERENCES transactions.household(id);


--
-- Name: planned_cost_occurrence planned_cost_occurrence_planned_cost_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_occurrence
    ADD CONSTRAINT planned_cost_occurrence_planned_cost_id_fkey FOREIGN KEY (planned_cost_id) REFERENCES transactions.planned_cost(id) ON DELETE CASCADE;


--
-- Name: planned_cost_payment planned_cost_payment_planned_cost_id_due_on_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_payment
    ADD CONSTRAINT planned_cost_payment_planned_cost_id_due_on_fkey FOREIGN KEY (planned_cost_id, due_on) REFERENCES transactions.planned_cost_occurrence(planned_cost_id, due_on) ON DELETE CASCADE;


--
-- Name: planned_cost_payment planned_cost_payment_transaction_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_payment
    ADD CONSTRAINT planned_cost_payment_transaction_id_fkey FOREIGN KEY (transaction_id) REFERENCES transactions.transaction(id);


--
-- Name: planned_cost_price planned_cost_price_planned_cost_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_price
    ADD CONSTRAINT planned_cost_price_planned_cost_id_fkey FOREIGN KEY (planned_cost_id) REFERENCES transactions.planned_cost(id) ON DELETE CASCADE;


--
-- Name: planned_cost_statement_name planned_cost_statement_name_planned_cost_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_statement_name
    ADD CONSTRAINT planned_cost_statement_name_planned_cost_id_fkey FOREIGN KEY (planned_cost_id) REFERENCES transactions.planned_cost(id) ON DELETE CASCADE;


--
-- Name: planned_cost_unlinked planned_cost_unlinked_planned_cost_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_unlinked
    ADD CONSTRAINT planned_cost_unlinked_planned_cost_id_fkey FOREIGN KEY (planned_cost_id) REFERENCES transactions.planned_cost(id) ON DELETE CASCADE;


--
-- Name: planned_cost_unlinked planned_cost_unlinked_transaction_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_unlinked
    ADD CONSTRAINT planned_cost_unlinked_transaction_id_fkey FOREIGN KEY (transaction_id) REFERENCES transactions.transaction(id);


--
-- Name: planned_cost planned_cost_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost
    ADD CONSTRAINT planned_cost_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: planned_cost planned_cost_user_id_paid_from_account_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost
    ADD CONSTRAINT planned_cost_user_id_paid_from_account_id_fkey FOREIGN KEY (user_id, paid_from_account_id) REFERENCES transactions.account(user_id, id);


--
-- Name: salary_rate salary_rate_income_source_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.salary_rate
    ADD CONSTRAINT salary_rate_income_source_id_fkey FOREIGN KEY (income_source_id) REFERENCES transactions.payroll(income_source_id) ON DELETE CASCADE;


--
-- Name: transaction transaction_account_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.transaction
    ADD CONSTRAINT transaction_account_fkey FOREIGN KEY (author_id, account_id) REFERENCES transactions.account(user_id, id);


--
-- Name: transaction transaction_author_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.transaction
    ADD CONSTRAINT transaction_author_id_fkey FOREIGN KEY (author_id) REFERENCES transactions.users(id);


--
-- Name: transaction transaction_category_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.transaction
    ADD CONSTRAINT transaction_category_id_fkey FOREIGN KEY (category_id) REFERENCES transactions.category(id);


--
-- Name: transaction_checkpoint transaction_checkpoint_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.transaction_checkpoint
    ADD CONSTRAINT transaction_checkpoint_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: transaction transaction_deleted_by_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.transaction
    ADD CONSTRAINT transaction_deleted_by_user_id_fkey FOREIGN KEY (deleted_by_user_id) REFERENCES transactions.users(id);


--
-- Name: transaction transaction_household_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.transaction
    ADD CONSTRAINT transaction_household_id_fkey FOREIGN KEY (household_id) REFERENCES transactions.household(id);


--
-- PostgreSQL database dump complete
--

\unrestrict dbmate


--
-- Dbmate schema migrations
--

INSERT INTO transactions.schema_migrations (version) VALUES
    ('20251130194702'),
    ('20260120030638'),
    ('20260505000000'),
    ('20260508000000'),
    ('20260510000000'),
    ('20261224010000'),
    ('20261224020000');
