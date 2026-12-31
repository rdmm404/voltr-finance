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
    payment_day smallint,
    closed_on date,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT account_check CHECK ((((kind)::text = 'card'::text) = (payment_day IS NOT NULL))),
    CONSTRAINT account_kind_check CHECK (((kind)::text = ANY ((ARRAY['chequing'::character varying, 'card'::character varying, 'savings'::character varying, 'investment'::character varying])::text[]))),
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
    recorded_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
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
    recorded_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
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
    transferred_on date NOT NULL,
    transferred_at timestamp with time zone,
    notes text DEFAULT ''::text NOT NULL,
    recorded_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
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
    changed_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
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
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT cash_settings_check_days_check CHECK ((check_days >= 1)),
    CONSTRAINT cash_settings_cushion_check CHECK ((cushion >= (0)::numeric)),
    CONSTRAINT cash_settings_horizon_days_check CHECK (((horizon_days >= 0) AND (horizon_days <= 366))),
    CONSTRAINT cash_settings_max_age_days_check CHECK ((max_age_days >= 0)),
    CONSTRAINT cash_settings_save_from_months_check CHECK (((save_from_months >= 1) AND (save_from_months <= 120)))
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
-- Name: goal; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.goal (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    name character varying NOT NULL,
    kind character varying NOT NULL,
    priority integer NOT NULL,
    spend_rule character varying,
    spend_on date,
    advance_amount numeric(12,2),
    advance_on date,
    monthly_cost numeric(12,2) DEFAULT 0 NOT NULL,
    pays_shortfall boolean DEFAULT true NOT NULL,
    account_id bigint,
    registered boolean DEFAULT false NOT NULL,
    borrow_rank smallint,
    private boolean DEFAULT false NOT NULL,
    status character varying DEFAULT 'active'::character varying NOT NULL,
    confidence character varying DEFAULT 'confirmed'::character varying NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT goal_advance_amount_check CHECK ((advance_amount > (0)::numeric)),
    CONSTRAINT goal_advance_on_check CHECK ((EXTRACT(day FROM advance_on) = (1)::numeric)),
    CONSTRAINT goal_check CHECK ((((kind)::text = 'keep'::text) = (spend_rule IS NULL))),
    CONSTRAINT goal_check1 CHECK (((NOT ((spend_rule)::text IS DISTINCT FROM 'month'::text)) = (spend_on IS NOT NULL))),
    CONSTRAINT goal_check2 CHECK (((advance_amount IS NULL) = (advance_on IS NULL))),
    CONSTRAINT goal_check3 CHECK ((((kind)::text = 'buy'::text) OR ((advance_amount IS NULL) AND (monthly_cost = (0)::numeric)))),
    CONSTRAINT goal_confidence_check CHECK (((confidence)::text = ANY ((ARRAY['confirmed'::character varying, 'assumed'::character varying, 'rough'::character varying])::text[]))),
    CONSTRAINT goal_kind_check CHECK (((kind)::text = ANY ((ARRAY['keep'::character varying, 'buy'::character varying])::text[]))),
    CONSTRAINT goal_monthly_cost_check CHECK ((monthly_cost >= (0)::numeric)),
    CONSTRAINT goal_name_check CHECK (((name)::text <> ''::text)),
    CONSTRAINT goal_spend_on_check CHECK ((EXTRACT(day FROM spend_on) = (1)::numeric)),
    CONSTRAINT goal_spend_rule_check CHECK (((spend_rule)::text = ANY ((ARRAY['funded'::character varying, 'month'::character varying])::text[]))),
    CONSTRAINT goal_status_check CHECK (((status)::text = ANY ((ARRAY['active'::character varying, 'paused'::character varying, 'done'::character varying])::text[])))
);


--
-- Name: goal_earmark; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.goal_earmark (
    id bigint NOT NULL,
    goal_id bigint NOT NULL,
    amount numeric(12,2) NOT NULL,
    effective_on date NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    recorded_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT goal_earmark_amount_check CHECK ((amount <> (0)::numeric))
);


--
-- Name: goal_earmark_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.goal_earmark ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.goal_earmark_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: goal_follow_cost; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.goal_follow_cost (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    goal_id bigint NOT NULL,
    name character varying NOT NULL,
    amount numeric(12,2) NOT NULL,
    months_after integer NOT NULL,
    not_before date,
    confidence character varying DEFAULT 'confirmed'::character varying NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    CONSTRAINT goal_follow_cost_amount_check CHECK ((amount > (0)::numeric)),
    CONSTRAINT goal_follow_cost_confidence_check CHECK (((confidence)::text = ANY ((ARRAY['confirmed'::character varying, 'assumed'::character varying, 'rough'::character varying])::text[]))),
    CONSTRAINT goal_follow_cost_months_after_check CHECK ((months_after >= 0)),
    CONSTRAINT goal_follow_cost_name_check CHECK (((name)::text <> ''::text)),
    CONSTRAINT goal_follow_cost_not_before_check CHECK ((EXTRACT(day FROM not_before) = (1)::numeric))
);


--
-- Name: goal_follow_cost_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.goal_follow_cost ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.goal_follow_cost_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: goal_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.goal ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.goal_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: goal_part; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.goal_part (
    goal_id bigint NOT NULL,
    "position" smallint NOT NULL,
    name character varying DEFAULT ''::character varying NOT NULL,
    amount numeric(12,2) NOT NULL,
    confidence character varying DEFAULT 'confirmed'::character varying NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    CONSTRAINT goal_part_amount_check CHECK ((amount >= (0)::numeric)),
    CONSTRAINT goal_part_confidence_check CHECK (((confidence)::text = ANY ((ARRAY['confirmed'::character varying, 'assumed'::character varying, 'rough'::character varying])::text[])))
);


--
-- Name: goal_prerequisite; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.goal_prerequisite (
    goal_id bigint NOT NULL,
    planned_cost_id bigint NOT NULL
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
    pattern character varying NOT NULL,
    anchor_on date NOT NULL,
    second_day smallint,
    amount numeric(12,2) NOT NULL,
    ends_on date,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT income_source_amount_check CHECK ((amount > (0)::numeric)),
    CONSTRAINT income_source_check CHECK ((((pattern)::text = 'semimonthly'::text) = (second_day IS NOT NULL))),
    CONSTRAINT income_source_name_check CHECK (((name)::text <> ''::text)),
    CONSTRAINT income_source_pattern_check CHECK (((pattern)::text = ANY ((ARRAY['weekly'::character varying, 'biweekly'::character varying, 'semimonthly'::character varying, 'monthly'::character varying])::text[]))),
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
    CONSTRAINT match_tier_rate_check CHECK ((rate >= (0)::numeric)),
    CONSTRAINT match_tier_up_to_percent_check CHECK ((up_to_percent > (0)::numeric))
);


--
-- Name: pay_deduction; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.pay_deduction (
    income_source_id bigint NOT NULL,
    name character varying NOT NULL,
    per_pay numeric(12,2) NOT NULL,
    confidence character varying DEFAULT 'confirmed'::character varying NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    CONSTRAINT pay_deduction_confidence_check CHECK (((confidence)::text = ANY ((ARRAY['confirmed'::character varying, 'assumed'::character varying, 'rough'::character varying])::text[]))),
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
    received_on date,
    received_at timestamp with time zone,
    received_amount numeric(12,2),
    set_aside_amount numeric(12,2),
    set_aside_transfer_id bigint,
    waiting_as_of timestamp with time zone,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT paycheque_check CHECK (((received_on IS NULL) = (received_amount IS NULL))),
    CONSTRAINT paycheque_check1 CHECK (((received_at IS NULL) OR (received_on IS NOT NULL))),
    CONSTRAINT paycheque_check2 CHECK (((waiting_as_of IS NULL) OR (received_on IS NULL))),
    CONSTRAINT paycheque_expected_amount_check CHECK ((expected_amount >= (0)::numeric)),
    CONSTRAINT paycheque_origin_check CHECK (((origin)::text = ANY ((ARRAY['schedule'::character varying, 'manual'::character varying])::text[]))),
    CONSTRAINT paycheque_received_amount_check CHECK ((received_amount >= (0)::numeric)),
    CONSTRAINT paycheque_set_aside_amount_check CHECK ((set_aside_amount >= (0)::numeric))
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
    refund_month smallint,
    withholding_scale numeric(8,6) DEFAULT 1 NOT NULL,
    shared_household_id bigint,
    confidence character varying DEFAULT 'confirmed'::character varying NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT payroll_confidence_check CHECK (((confidence)::text = ANY ((ARRAY['confirmed'::character varying, 'assumed'::character varying, 'rough'::character varying])::text[]))),
    CONSTRAINT payroll_refund_month_check CHECK (((refund_month >= 1) AND (refund_month <= 12))),
    CONSTRAINT payroll_retirement_from_check CHECK ((EXTRACT(day FROM retirement_from) = (1)::numeric)),
    CONSTRAINT payroll_retirement_percent_check CHECK (((retirement_percent >= (0)::numeric) AND (retirement_percent <= (100)::numeric))),
    CONSTRAINT payroll_withholding_scale_check CHECK ((withholding_scale > (0)::numeric))
);


--
-- Name: payroll_year_to_date; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.payroll_year_to_date (
    income_source_id bigint NOT NULL,
    through_on date NOT NULL,
    gross numeric(12,2) NOT NULL,
    cpp numeric(12,2) NOT NULL,
    cpp2 numeric(12,2) NOT NULL,
    ei numeric(12,2) NOT NULL,
    retirement numeric(12,2) DEFAULT 0 NOT NULL,
    tax_saved numeric(12,2) DEFAULT 0 NOT NULL,
    last_year_tax_saved numeric(12,2) DEFAULT 0 NOT NULL,
    confidence character varying DEFAULT 'confirmed'::character varying NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    CONSTRAINT payroll_year_to_date_confidence_check CHECK (((confidence)::text = ANY ((ARRAY['confirmed'::character varying, 'assumed'::character varying, 'rough'::character varying])::text[]))),
    CONSTRAINT payroll_year_to_date_cpp2_check CHECK ((cpp2 >= (0)::numeric)),
    CONSTRAINT payroll_year_to_date_cpp_check CHECK ((cpp >= (0)::numeric)),
    CONSTRAINT payroll_year_to_date_ei_check CHECK ((ei >= (0)::numeric)),
    CONSTRAINT payroll_year_to_date_gross_check CHECK ((gross >= (0)::numeric)),
    CONSTRAINT payroll_year_to_date_last_year_tax_saved_check CHECK ((last_year_tax_saved >= (0)::numeric)),
    CONSTRAINT payroll_year_to_date_retirement_check CHECK ((retirement >= (0)::numeric)),
    CONSTRAINT payroll_year_to_date_tax_saved_check CHECK ((tax_saved >= (0)::numeric))
);


--
-- Name: plan_assumption; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.plan_assumption (
    user_id bigint NOT NULL,
    name character varying NOT NULL,
    value numeric(14,4) NOT NULL,
    confidence character varying DEFAULT 'confirmed'::character varying NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT plan_assumption_confidence_check CHECK (((confidence)::text = ANY ((ARRAY['confirmed'::character varying, 'assumed'::character varying, 'rough'::character varying])::text[]))),
    CONSTRAINT plan_assumption_name_check CHECK (((name)::text = ANY ((ARRAY['flexible_monthly'::character varying, 'off_the_top_percent'::character varying, 'savings_target'::character varying, 'savings_target_tolerance'::character varying, 'inflation_percent'::character varying, 'frozen_tax_year'::character varying, 'overflow_borrow_rank'::character varying])::text[]))),
    CONSTRAINT plan_assumption_value_check CHECK ((value >= (0)::numeric))
);


--
-- Name: plan_correction_off; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.plan_correction_off (
    user_id bigint NOT NULL,
    name character varying NOT NULL,
    CONSTRAINT plan_correction_off_name_check CHECK (((name)::text = ANY ((ARRAY['pay_goal_shortfalls'::character varying, 'running_costs_are_spending'::character varying, 'index_tax_tables'::character varying, 'deduct_enhanced_cpp'::character varying, 'claim_employment_amount'::character varying, 'cpp_by_payroll_formula'::character varying, 'inflate_running_costs'::character varying, 'inflate_keep_targets'::character varying, 'published_tax_tables'::character varying])::text[])))
);


--
-- Name: plan_snapshot; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.plan_snapshot (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    name character varying DEFAULT ''::character varying NOT NULL,
    origin character varying DEFAULT 'manual'::character varying NOT NULL,
    rough boolean DEFAULT false NOT NULL,
    taken_on date NOT NULL,
    inputs jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT plan_snapshot_origin_check CHECK (((origin)::text = ANY ((ARRAY['manual'::character varying, 'monthly'::character varying, 'before_change'::character varying])::text[])))
);


--
-- Name: plan_snapshot_goal; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.plan_snapshot_goal (
    plan_snapshot_id bigint NOT NULL,
    month date NOT NULL,
    goal_id bigint NOT NULL,
    balance numeric(12,2) NOT NULL
);


--
-- Name: plan_snapshot_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.plan_snapshot ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.plan_snapshot_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: plan_snapshot_month; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.plan_snapshot_month (
    plan_snapshot_id bigint NOT NULL,
    month date NOT NULL,
    take_home numeric(12,2) NOT NULL,
    spending numeric(12,2) NOT NULL,
    chequing numeric(12,2) NOT NULL,
    saved numeric(12,2) NOT NULL,
    savings_target numeric(12,2),
    CONSTRAINT plan_snapshot_month_month_check CHECK ((EXTRACT(day FROM month) = (1)::numeric))
);


--
-- Name: plan_snapshot_outcome; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.plan_snapshot_outcome (
    plan_snapshot_id bigint NOT NULL,
    goal_id bigint NOT NULL,
    name character varying NOT NULL,
    private boolean NOT NULL,
    target numeric(12,2) NOT NULL,
    funded_month date,
    spent_month date,
    shortfall numeric(12,2) DEFAULT 0 NOT NULL,
    CONSTRAINT plan_snapshot_outcome_funded_month_check CHECK ((EXTRACT(day FROM funded_month) = (1)::numeric)),
    CONSTRAINT plan_snapshot_outcome_spent_month_check CHECK ((EXTRACT(day FROM spent_month) = (1)::numeric))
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
    ends_on date,
    category_id bigint,
    household_id bigint,
    paid_from_account_id bigint,
    budget_month_offset smallint DEFAULT 0 NOT NULL,
    notes text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT planned_cost_amount_check CHECK ((amount > (0)::numeric)),
    CONSTRAINT planned_cost_budget_month_offset_check CHECK ((budget_month_offset = ANY (ARRAY[0, 1]))),
    CONSTRAINT planned_cost_check CHECK (((category_id IS NOT NULL) OR ((household_id IS NULL) AND (budget_month_offset = 0)))),
    CONSTRAINT planned_cost_check1 CHECK ((((kind)::text = 'one_off'::text) = (every_count IS NULL))),
    CONSTRAINT planned_cost_check2 CHECK (((every_count IS NULL) = (every_unit IS NULL))),
    CONSTRAINT planned_cost_every_count_check CHECK (((every_count >= 1) AND (every_count <= 120))),
    CONSTRAINT planned_cost_every_unit_check CHECK (((every_unit)::text = ANY ((ARRAY['week'::character varying, 'month'::character varying, 'year'::character varying])::text[]))),
    CONSTRAINT planned_cost_kind_check CHECK (((kind)::text = ANY ((ARRAY['one_off'::character varying, 'bill'::character varying, 'subscription'::character varying])::text[]))),
    CONSTRAINT planned_cost_name_check CHECK (((name)::text <> ''::text))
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
-- Name: planned_cost_name; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.planned_cost_name (
    planned_cost_id bigint NOT NULL,
    name character varying NOT NULL,
    CONSTRAINT planned_cost_name_name_check CHECK (((name)::text <> ''::text))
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
    paid_on date,
    paid_at timestamp with time zone,
    paid_from_account_id bigint,
    transaction_id bigint,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT planned_cost_occurrence_amount_check CHECK ((amount > (0)::numeric)),
    CONSTRAINT planned_cost_occurrence_check CHECK ((((status)::text = 'paid'::text) = (paid_on IS NOT NULL))),
    CONSTRAINT planned_cost_occurrence_check1 CHECK (((paid_at IS NULL) OR (paid_on IS NOT NULL))),
    CONSTRAINT planned_cost_occurrence_check2 CHECK ((((status)::text = 'paid'::text) OR ((paid_from_account_id IS NULL) AND (transaction_id IS NULL)))),
    CONSTRAINT planned_cost_occurrence_status_check CHECK (((status)::text = ANY ((ARRAY['expected'::character varying, 'paid'::character varying, 'skipped'::character varying])::text[])))
);


--
-- Name: planned_cost_price; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.planned_cost_price (
    planned_cost_id bigint NOT NULL,
    starts_on date NOT NULL,
    amount numeric(12,2) NOT NULL,
    CONSTRAINT planned_cost_price_amount_check CHECK ((amount > (0)::numeric))
);


--
-- Name: registered_limit; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.registered_limit (
    user_id bigint NOT NULL,
    year integer NOT NULL,
    amount numeric(12,2) NOT NULL,
    confidence character varying DEFAULT 'confirmed'::character varying NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    CONSTRAINT registered_limit_amount_check CHECK ((amount >= (0)::numeric)),
    CONSTRAINT registered_limit_confidence_check CHECK (((confidence)::text = ANY ((ARRAY['confirmed'::character varying, 'assumed'::character varying, 'rough'::character varying])::text[]))),
    CONSTRAINT registered_limit_year_check CHECK (((year >= 2000) AND (year <= 2200)))
);


--
-- Name: registered_room; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.registered_room (
    user_id bigint NOT NULL,
    as_of date NOT NULL,
    amount numeric(12,2) NOT NULL,
    withdrawn_this_year numeric(12,2) DEFAULT 0 NOT NULL,
    confidence character varying DEFAULT 'confirmed'::character varying NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    CONSTRAINT registered_room_confidence_check CHECK (((confidence)::text = ANY ((ARRAY['confirmed'::character varying, 'assumed'::character varying, 'rough'::character varying])::text[]))),
    CONSTRAINT registered_room_withdrawn_this_year_check CHECK ((withdrawn_this_year >= (0)::numeric))
);


--
-- Name: salary_rate; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.salary_rate (
    income_source_id bigint NOT NULL,
    effective_on date NOT NULL,
    annual numeric(12,2) NOT NULL,
    confidence character varying DEFAULT 'confirmed'::character varying NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    CONSTRAINT salary_rate_annual_check CHECK ((annual > (0)::numeric)),
    CONSTRAINT salary_rate_confidence_check CHECK (((confidence)::text = ANY ((ARRAY['confirmed'::character varying, 'assumed'::character varying, 'rough'::character varying])::text[])))
);


--
-- Name: scenario; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.scenario (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    name character varying NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    changes jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT scenario_changes_check CHECK ((jsonb_typeof(changes) = 'array'::text)),
    CONSTRAINT scenario_name_check CHECK (((name)::text <> ''::text))
);


--
-- Name: scenario_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.scenario ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.scenario_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: schema_migrations; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.schema_migrations (
    version character varying NOT NULL
);


--
-- Name: set_aside_rule; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.set_aside_rule (
    id bigint NOT NULL,
    income_source_id bigint NOT NULL,
    pay_of_month smallint,
    amount numeric(12,2),
    starts_on date NOT NULL,
    ends_on date,
    CONSTRAINT set_aside_rule_amount_check CHECK ((amount > (0)::numeric)),
    CONSTRAINT set_aside_rule_pay_of_month_check CHECK (((pay_of_month >= 1) AND (pay_of_month <= 5)))
);


--
-- Name: set_aside_rule_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.set_aside_rule ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.set_aside_rule_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: spending_rise; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.spending_rise (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    category_id bigint,
    anniversary_month smallint NOT NULL,
    first_year integer NOT NULL,
    CONSTRAINT spending_rise_anniversary_month_check CHECK (((anniversary_month >= 1) AND (anniversary_month <= 12))),
    CONSTRAINT spending_rise_first_year_check CHECK (((first_year >= 2000) AND (first_year <= 2200)))
);


--
-- Name: spending_rise_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.spending_rise ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.spending_rise_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: spending_rise_rate; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.spending_rise_rate (
    spending_rise_id bigint NOT NULL,
    from_year integer NOT NULL,
    percent numeric(6,3) NOT NULL,
    confidence character varying DEFAULT 'assumed'::character varying NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    CONSTRAINT spending_rise_rate_confidence_check CHECK (((confidence)::text = ANY ((ARRAY['confirmed'::character varying, 'assumed'::character varying, 'rough'::character varying])::text[]))),
    CONSTRAINT spending_rise_rate_from_year_check CHECK (((from_year >= 2000) AND (from_year <= 2200))),
    CONSTRAINT spending_rise_rate_percent_check CHECK (((percent >= ('-50'::integer)::numeric) AND (percent <= (100)::numeric)))
);


--
-- Name: tax_bracket; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.tax_bracket (
    year integer NOT NULL,
    schedule character varying NOT NULL,
    threshold numeric(12,2) NOT NULL,
    rate numeric(7,5) NOT NULL,
    frozen boolean DEFAULT false NOT NULL,
    CONSTRAINT tax_bracket_schedule_check CHECK (((schedule)::text = ANY ((ARRAY['federal'::character varying, 'provincial'::character varying, 'surtax'::character varying])::text[])))
);


--
-- Name: tax_health_premium; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.tax_health_premium (
    year integer NOT NULL,
    over_income numeric(12,2) NOT NULL,
    base numeric(12,2) NOT NULL,
    rate numeric(7,5) NOT NULL,
    maximum numeric(12,2) NOT NULL
);


--
-- Name: tax_year; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.tax_year (
    year integer NOT NULL,
    cpp_rate numeric(7,5) NOT NULL,
    cpp_base_rate numeric(7,5) NOT NULL,
    cpp_exemption numeric(12,2) NOT NULL,
    cpp_maximum numeric(12,2) NOT NULL,
    ympe numeric(12,2) NOT NULL,
    cpp2_rate numeric(7,5) NOT NULL,
    cpp2_maximum numeric(12,2) NOT NULL,
    yampe numeric(12,2) NOT NULL,
    ei_rate numeric(7,5) NOT NULL,
    ei_maximum numeric(12,2) NOT NULL,
    ei_insurable numeric(12,2) NOT NULL,
    employment_amount numeric(12,2) NOT NULL,
    federal_basic_amount numeric(12,2) NOT NULL,
    provincial_basic_amount numeric(12,2) NOT NULL,
    source_url text NOT NULL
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
    recorded_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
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
-- Name: yearly_refund; Type: TABLE; Schema: transactions; Owner: -
--

CREATE TABLE transactions.yearly_refund (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    name character varying NOT NULL,
    month smallint NOT NULL,
    amount numeric(12,2) NOT NULL,
    phase_out numeric(12,2),
    confidence character varying DEFAULT 'assumed'::character varying NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    CONSTRAINT yearly_refund_amount_check CHECK ((amount >= (0)::numeric)),
    CONSTRAINT yearly_refund_confidence_check CHECK (((confidence)::text = ANY ((ARRAY['confirmed'::character varying, 'assumed'::character varying, 'rough'::character varying])::text[]))),
    CONSTRAINT yearly_refund_month_check CHECK (((month >= 1) AND (month <= 12))),
    CONSTRAINT yearly_refund_name_check CHECK (((name)::text <> ''::text)),
    CONSTRAINT yearly_refund_phase_out_check CHECK ((phase_out > (0)::numeric))
);


--
-- Name: yearly_refund_id_seq; Type: SEQUENCE; Schema: transactions; Owner: -
--

ALTER TABLE transactions.yearly_refund ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME transactions.yearly_refund_id_seq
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
-- Name: goal_earmark goal_earmark_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.goal_earmark
    ADD CONSTRAINT goal_earmark_pkey PRIMARY KEY (id);


--
-- Name: goal_follow_cost goal_follow_cost_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.goal_follow_cost
    ADD CONSTRAINT goal_follow_cost_pkey PRIMARY KEY (id);


--
-- Name: goal_part goal_part_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.goal_part
    ADD CONSTRAINT goal_part_pkey PRIMARY KEY (goal_id, "position");


--
-- Name: goal goal_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.goal
    ADD CONSTRAINT goal_pkey PRIMARY KEY (id);


--
-- Name: goal_prerequisite goal_prerequisite_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.goal_prerequisite
    ADD CONSTRAINT goal_prerequisite_pkey PRIMARY KEY (goal_id, planned_cost_id);


--
-- Name: goal goal_user_id_id_key; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.goal
    ADD CONSTRAINT goal_user_id_id_key UNIQUE (user_id, id);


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
-- Name: paycheque paycheque_set_aside_transfer_id_key; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.paycheque
    ADD CONSTRAINT paycheque_set_aside_transfer_id_key UNIQUE (set_aside_transfer_id);


--
-- Name: payroll payroll_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.payroll
    ADD CONSTRAINT payroll_pkey PRIMARY KEY (income_source_id);


--
-- Name: payroll_year_to_date payroll_year_to_date_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.payroll_year_to_date
    ADD CONSTRAINT payroll_year_to_date_pkey PRIMARY KEY (income_source_id, through_on);


--
-- Name: plan_assumption plan_assumption_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.plan_assumption
    ADD CONSTRAINT plan_assumption_pkey PRIMARY KEY (user_id, name);


--
-- Name: plan_correction_off plan_correction_off_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.plan_correction_off
    ADD CONSTRAINT plan_correction_off_pkey PRIMARY KEY (user_id, name);


--
-- Name: plan_snapshot_goal plan_snapshot_goal_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.plan_snapshot_goal
    ADD CONSTRAINT plan_snapshot_goal_pkey PRIMARY KEY (plan_snapshot_id, month, goal_id);


--
-- Name: plan_snapshot_month plan_snapshot_month_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.plan_snapshot_month
    ADD CONSTRAINT plan_snapshot_month_pkey PRIMARY KEY (plan_snapshot_id, month);


--
-- Name: plan_snapshot_outcome plan_snapshot_outcome_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.plan_snapshot_outcome
    ADD CONSTRAINT plan_snapshot_outcome_pkey PRIMARY KEY (plan_snapshot_id, goal_id);


--
-- Name: plan_snapshot plan_snapshot_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.plan_snapshot
    ADD CONSTRAINT plan_snapshot_pkey PRIMARY KEY (id);


--
-- Name: planned_cost_name planned_cost_name_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_name
    ADD CONSTRAINT planned_cost_name_pkey PRIMARY KEY (planned_cost_id, name);


--
-- Name: planned_cost_occurrence planned_cost_occurrence_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_occurrence
    ADD CONSTRAINT planned_cost_occurrence_pkey PRIMARY KEY (planned_cost_id, due_on);


--
-- Name: planned_cost_occurrence planned_cost_occurrence_transaction_id_key; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_occurrence
    ADD CONSTRAINT planned_cost_occurrence_transaction_id_key UNIQUE (transaction_id);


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
-- Name: registered_limit registered_limit_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.registered_limit
    ADD CONSTRAINT registered_limit_pkey PRIMARY KEY (user_id, year);


--
-- Name: registered_room registered_room_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.registered_room
    ADD CONSTRAINT registered_room_pkey PRIMARY KEY (user_id, as_of);


--
-- Name: salary_rate salary_rate_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.salary_rate
    ADD CONSTRAINT salary_rate_pkey PRIMARY KEY (income_source_id, effective_on);


--
-- Name: scenario scenario_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.scenario
    ADD CONSTRAINT scenario_pkey PRIMARY KEY (id);


--
-- Name: schema_migrations schema_migrations_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.schema_migrations
    ADD CONSTRAINT schema_migrations_pkey PRIMARY KEY (version);


--
-- Name: set_aside_rule set_aside_rule_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.set_aside_rule
    ADD CONSTRAINT set_aside_rule_pkey PRIMARY KEY (id);


--
-- Name: spending_rise spending_rise_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.spending_rise
    ADD CONSTRAINT spending_rise_pkey PRIMARY KEY (id);


--
-- Name: spending_rise_rate spending_rise_rate_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.spending_rise_rate
    ADD CONSTRAINT spending_rise_rate_pkey PRIMARY KEY (spending_rise_id, from_year);


--
-- Name: tax_bracket tax_bracket_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.tax_bracket
    ADD CONSTRAINT tax_bracket_pkey PRIMARY KEY (year, schedule, threshold);


--
-- Name: tax_health_premium tax_health_premium_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.tax_health_premium
    ADD CONSTRAINT tax_health_premium_pkey PRIMARY KEY (year, over_income);


--
-- Name: tax_year tax_year_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.tax_year
    ADD CONSTRAINT tax_year_pkey PRIMARY KEY (year);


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
-- Name: yearly_refund yearly_refund_pkey; Type: CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.yearly_refund
    ADD CONSTRAINT yearly_refund_pkey PRIMARY KEY (id);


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

CREATE INDEX idx_account_transfer_user ON transactions.account_transfer USING btree (user_id, transferred_on DESC, id DESC);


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
-- Name: idx_goal_earmark_goal; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_goal_earmark_goal ON transactions.goal_earmark USING btree (goal_id, effective_on);


--
-- Name: idx_goal_follow_cost_name; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_goal_follow_cost_name ON transactions.goal_follow_cost USING btree (goal_id, lower((name)::text));


--
-- Name: idx_goal_name; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_goal_name ON transactions.goal USING btree (user_id, lower((name)::text)) WHERE ((status)::text <> 'done'::text);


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
-- Name: idx_plan_snapshot_before_change; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_plan_snapshot_before_change ON transactions.plan_snapshot USING btree (user_id, taken_on) WHERE ((origin)::text = 'before_change'::text);


--
-- Name: idx_plan_snapshot_monthly; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_plan_snapshot_monthly ON transactions.plan_snapshot USING btree (user_id, (((EXTRACT(year FROM taken_on) * (12)::numeric) + EXTRACT(month FROM taken_on)))) WHERE ((origin)::text = 'monthly'::text);


--
-- Name: idx_plan_snapshot_user; Type: INDEX; Schema: transactions; Owner: -
--

CREATE INDEX idx_plan_snapshot_user ON transactions.plan_snapshot USING btree (user_id, taken_on DESC, id DESC);


--
-- Name: idx_planned_cost_open_name; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_planned_cost_open_name ON transactions.planned_cost USING btree (user_id, lower((name)::text)) WHERE (ends_on IS NULL);


--
-- Name: idx_scenario_name; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_scenario_name ON transactions.scenario USING btree (user_id, lower((name)::text));


--
-- Name: idx_spending_rise_category; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_spending_rise_category ON transactions.spending_rise USING btree (user_id, COALESCE(category_id, (0)::bigint));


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
-- Name: idx_yearly_refund_name; Type: INDEX; Schema: transactions; Owner: -
--

CREATE UNIQUE INDEX idx_yearly_refund_name ON transactions.yearly_refund USING btree (user_id, lower((name)::text));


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
-- Name: goal_earmark goal_earmark_no_update; Type: TRIGGER; Schema: transactions; Owner: -
--

CREATE TRIGGER goal_earmark_no_update BEFORE UPDATE ON transactions.goal_earmark FOR EACH ROW EXECUTE FUNCTION transactions.cash_history_is_append_only();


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
-- Name: goal_earmark goal_earmark_goal_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.goal_earmark
    ADD CONSTRAINT goal_earmark_goal_id_fkey FOREIGN KEY (goal_id) REFERENCES transactions.goal(id);


--
-- Name: goal_follow_cost goal_follow_cost_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.goal_follow_cost
    ADD CONSTRAINT goal_follow_cost_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: goal_follow_cost goal_follow_cost_user_id_goal_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.goal_follow_cost
    ADD CONSTRAINT goal_follow_cost_user_id_goal_id_fkey FOREIGN KEY (user_id, goal_id) REFERENCES transactions.goal(user_id, id) ON DELETE CASCADE;


--
-- Name: goal_part goal_part_goal_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.goal_part
    ADD CONSTRAINT goal_part_goal_id_fkey FOREIGN KEY (goal_id) REFERENCES transactions.goal(id) ON DELETE CASCADE;


--
-- Name: goal_prerequisite goal_prerequisite_goal_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.goal_prerequisite
    ADD CONSTRAINT goal_prerequisite_goal_id_fkey FOREIGN KEY (goal_id) REFERENCES transactions.goal(id) ON DELETE CASCADE;


--
-- Name: goal_prerequisite goal_prerequisite_planned_cost_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.goal_prerequisite
    ADD CONSTRAINT goal_prerequisite_planned_cost_id_fkey FOREIGN KEY (planned_cost_id) REFERENCES transactions.planned_cost(id) ON DELETE CASCADE;


--
-- Name: goal goal_user_id_account_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.goal
    ADD CONSTRAINT goal_user_id_account_id_fkey FOREIGN KEY (user_id, account_id) REFERENCES transactions.account(user_id, id);


--
-- Name: goal goal_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.goal
    ADD CONSTRAINT goal_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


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
-- Name: paycheque paycheque_set_aside_transfer_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.paycheque
    ADD CONSTRAINT paycheque_set_aside_transfer_id_fkey FOREIGN KEY (set_aside_transfer_id) REFERENCES transactions.account_transfer(id) ON DELETE SET NULL;


--
-- Name: payroll payroll_income_source_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.payroll
    ADD CONSTRAINT payroll_income_source_id_fkey FOREIGN KEY (income_source_id) REFERENCES transactions.income_source(id) ON DELETE CASCADE;


--
-- Name: payroll payroll_shared_household_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.payroll
    ADD CONSTRAINT payroll_shared_household_id_fkey FOREIGN KEY (shared_household_id) REFERENCES transactions.household(id);


--
-- Name: payroll_year_to_date payroll_year_to_date_income_source_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.payroll_year_to_date
    ADD CONSTRAINT payroll_year_to_date_income_source_id_fkey FOREIGN KEY (income_source_id) REFERENCES transactions.payroll(income_source_id) ON DELETE CASCADE;


--
-- Name: plan_assumption plan_assumption_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.plan_assumption
    ADD CONSTRAINT plan_assumption_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: plan_correction_off plan_correction_off_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.plan_correction_off
    ADD CONSTRAINT plan_correction_off_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: plan_snapshot_goal plan_snapshot_goal_plan_snapshot_id_month_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.plan_snapshot_goal
    ADD CONSTRAINT plan_snapshot_goal_plan_snapshot_id_month_fkey FOREIGN KEY (plan_snapshot_id, month) REFERENCES transactions.plan_snapshot_month(plan_snapshot_id, month) ON DELETE CASCADE;


--
-- Name: plan_snapshot_month plan_snapshot_month_plan_snapshot_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.plan_snapshot_month
    ADD CONSTRAINT plan_snapshot_month_plan_snapshot_id_fkey FOREIGN KEY (plan_snapshot_id) REFERENCES transactions.plan_snapshot(id) ON DELETE CASCADE;


--
-- Name: plan_snapshot_outcome plan_snapshot_outcome_plan_snapshot_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.plan_snapshot_outcome
    ADD CONSTRAINT plan_snapshot_outcome_plan_snapshot_id_fkey FOREIGN KEY (plan_snapshot_id) REFERENCES transactions.plan_snapshot(id) ON DELETE CASCADE;


--
-- Name: plan_snapshot plan_snapshot_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.plan_snapshot
    ADD CONSTRAINT plan_snapshot_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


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
-- Name: planned_cost_name planned_cost_name_planned_cost_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_name
    ADD CONSTRAINT planned_cost_name_planned_cost_id_fkey FOREIGN KEY (planned_cost_id) REFERENCES transactions.planned_cost(id) ON DELETE CASCADE;


--
-- Name: planned_cost_occurrence planned_cost_occurrence_paid_from_account_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_occurrence
    ADD CONSTRAINT planned_cost_occurrence_paid_from_account_id_fkey FOREIGN KEY (paid_from_account_id) REFERENCES transactions.account(id);


--
-- Name: planned_cost_occurrence planned_cost_occurrence_planned_cost_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_occurrence
    ADD CONSTRAINT planned_cost_occurrence_planned_cost_id_fkey FOREIGN KEY (planned_cost_id) REFERENCES transactions.planned_cost(id) ON DELETE CASCADE;


--
-- Name: planned_cost_occurrence planned_cost_occurrence_transaction_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_occurrence
    ADD CONSTRAINT planned_cost_occurrence_transaction_id_fkey FOREIGN KEY (transaction_id) REFERENCES transactions.transaction(id);


--
-- Name: planned_cost_price planned_cost_price_planned_cost_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.planned_cost_price
    ADD CONSTRAINT planned_cost_price_planned_cost_id_fkey FOREIGN KEY (planned_cost_id) REFERENCES transactions.planned_cost(id) ON DELETE CASCADE;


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
-- Name: registered_limit registered_limit_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.registered_limit
    ADD CONSTRAINT registered_limit_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: registered_room registered_room_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.registered_room
    ADD CONSTRAINT registered_room_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: salary_rate salary_rate_income_source_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.salary_rate
    ADD CONSTRAINT salary_rate_income_source_id_fkey FOREIGN KEY (income_source_id) REFERENCES transactions.payroll(income_source_id) ON DELETE CASCADE;


--
-- Name: scenario scenario_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.scenario
    ADD CONSTRAINT scenario_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: set_aside_rule set_aside_rule_income_source_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.set_aside_rule
    ADD CONSTRAINT set_aside_rule_income_source_id_fkey FOREIGN KEY (income_source_id) REFERENCES transactions.income_source(id) ON DELETE CASCADE;


--
-- Name: spending_rise spending_rise_category_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.spending_rise
    ADD CONSTRAINT spending_rise_category_id_fkey FOREIGN KEY (category_id) REFERENCES transactions.category(id);


--
-- Name: spending_rise_rate spending_rise_rate_spending_rise_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.spending_rise_rate
    ADD CONSTRAINT spending_rise_rate_spending_rise_id_fkey FOREIGN KEY (spending_rise_id) REFERENCES transactions.spending_rise(id) ON DELETE CASCADE;


--
-- Name: spending_rise spending_rise_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.spending_rise
    ADD CONSTRAINT spending_rise_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


--
-- Name: tax_bracket tax_bracket_year_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.tax_bracket
    ADD CONSTRAINT tax_bracket_year_fkey FOREIGN KEY (year) REFERENCES transactions.tax_year(year) ON DELETE CASCADE;


--
-- Name: tax_health_premium tax_health_premium_year_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.tax_health_premium
    ADD CONSTRAINT tax_health_premium_year_fkey FOREIGN KEY (year) REFERENCES transactions.tax_year(year) ON DELETE CASCADE;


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
-- Name: yearly_refund yearly_refund_user_id_fkey; Type: FK CONSTRAINT; Schema: transactions; Owner: -
--

ALTER TABLE ONLY transactions.yearly_refund
    ADD CONSTRAINT yearly_refund_user_id_fkey FOREIGN KEY (user_id) REFERENCES transactions.users(id);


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
    ('20261224020000'),
    ('20261224030000');
