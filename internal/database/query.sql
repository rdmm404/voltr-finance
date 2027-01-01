-- ******************* category *******************
-- WRITES

-- name: CreateCategory :one
INSERT INTO category (code, name, description)
VALUES ($1, $2, $3)
RETURNING *;

-- READS

-- name: ListCategories :many
SELECT * FROM category
WHERE (sqlc.arg(include_inactive)::bool OR is_active)
ORDER BY name ASC, id ASC;

-- name: GetCategoryById :one
SELECT * FROM category
WHERE id = $1;

-- name: GetActiveCategoryById :one
SELECT * FROM category
WHERE id = $1 AND is_active;

-- name: GetCategoryByCode :one
SELECT * FROM category
WHERE code = $1;

-- name: GetActiveCategoryByCode :one
SELECT * FROM category
WHERE code = $1 AND is_active;

-- WRITES

-- name: UpdateCategory :one
UPDATE category
SET
    name = CASE
        WHEN sqlc.arg(set_name)::bool THEN sqlc.arg(name)::VARCHAR
        ELSE name
    END,
    description = CASE
        WHEN sqlc.arg(set_description)::bool THEN sqlc.narg(description)::TEXT
        ELSE description
    END,
    updated_at = CURRENT_TIMESTAMP
WHERE code = sqlc.arg(code)::VARCHAR
RETURNING *;

-- name: DeactivateCategory :one
UPDATE category
SET is_active = false,
    updated_at = CURRENT_TIMESTAMP
WHERE code = $1
RETURNING *;

-- ******************* budget *******************
-- READS

-- name: GetHouseholdBudgetByPeriod :one
SELECT * FROM budget
WHERE household_id = sqlc.arg(household_id)::BIGINT
  AND user_id IS NULL
  AND period_start = sqlc.arg(period_start)::DATE
  AND period_end = sqlc.arg(period_end)::DATE;

-- name: GetUserBudgetByPeriod :one
SELECT * FROM budget
WHERE user_id = sqlc.arg(user_id)::BIGINT
  AND household_id IS NULL
  AND period_start = sqlc.arg(period_start)::DATE
  AND period_end = sqlc.arg(period_end)::DATE;

-- name: GetBudgetById :one
SELECT * FROM budget
WHERE id = sqlc.arg(id)::BIGINT;

-- name: LockBudgetForUpdate :one
SELECT id FROM budget
WHERE id = sqlc.arg(id)::BIGINT
FOR UPDATE;

-- name: GetLatestPriorHouseholdBudget :one
SELECT * FROM budget
WHERE household_id = sqlc.arg(household_id)::BIGINT
  AND user_id IS NULL
  AND period_start < sqlc.arg(period_start)::DATE
ORDER BY period_start DESC, id DESC
LIMIT 1;

-- name: GetLatestPriorUserBudget :one
SELECT * FROM budget
WHERE user_id = sqlc.arg(user_id)::BIGINT
  AND household_id IS NULL
  AND period_start < sqlc.arg(period_start)::DATE
ORDER BY period_start DESC, id DESC
LIMIT 1;

-- name: ListBudgetLines :many
SELECT * FROM budget_line
WHERE budget_id = sqlc.arg(budget_id)::BIGINT
ORDER BY sort_order ASC, id ASC;

-- name: ListBudgetLineCategories :many
SELECT
    blc.budget_id,
    blc.budget_line_id,
    blc.category_id,
    c.code AS category_code,
    c.name AS category_name
FROM budget_line_category blc
JOIN category c ON c.id = blc.category_id
WHERE blc.budget_id = sqlc.arg(budget_id)::BIGINT
ORDER BY blc.budget_line_id ASC, c.name ASC, c.id ASC;

-- name: GetBudgetLineById :one
SELECT * FROM budget_line
WHERE id = sqlc.arg(id)::BIGINT;

-- name: GetMaxBudgetLineSortOrder :one
-- Call only after LockBudgetForUpdate in the same transaction when allocating
-- an automatic sort order.
SELECT COALESCE(MAX(sort_order), 0)::INTEGER AS sort_order
FROM budget_line
WHERE budget_id = sqlc.arg(budget_id)::BIGINT;

-- The reports below count a transaction in its own budget month if it has one, in
-- that of the bill it paid (bills_in, bills_out), or else in the month of its date.

-- name: ListBudgetReportLines :many
SELECT
    bl.id,
    bl.budget_id,
    bl.name,
    bl.allocation_amount,
    bl.recurring_amount,
    ROUND(COALESCE(SUM(t.amount), 0)::NUMERIC, 2) AS actual_amount,
    bl.sort_order
FROM budget b
JOIN budget_line bl ON bl.budget_id = b.id
LEFT JOIN budget_line_category blc
    ON blc.budget_id = b.id
   AND blc.budget_line_id = bl.id
LEFT JOIN transaction t
    ON t.deleted_at IS NULL
   AND t.category_id = blc.category_id
   AND CASE
       WHEN t.budget_month IS NOT NULL THEN t.budget_month = b.period_start::DATE
       WHEN t.id = ANY(sqlc.arg(bills_in)::BIGINT[]) THEN TRUE
       WHEN t.id = ANY(sqlc.arg(bills_out)::BIGINT[]) THEN FALSE
       ELSE t.transaction_date >= (b.period_start::DATE::TIMESTAMP AT TIME ZONE 'America/Toronto')
        AND t.transaction_date < ((b.period_end::DATE + INTERVAL '1 day')::TIMESTAMP AT TIME ZONE 'America/Toronto')
   END
   AND (
       (b.household_id IS NOT NULL AND t.household_id = b.household_id)
       OR
       (b.user_id IS NOT NULL AND t.author_id = b.user_id AND t.household_id IS NULL)
   )
WHERE b.id = sqlc.arg(budget_id)::BIGINT
GROUP BY bl.id, bl.budget_id, bl.name, bl.allocation_amount, bl.sort_order
ORDER BY bl.sort_order ASC, bl.id ASC;

-- name: SumUncategorizedBudgetTransactions :one
SELECT ROUND(COALESCE(SUM(t.amount), 0)::NUMERIC, 2) AS actual_amount
FROM budget b
LEFT JOIN transaction t
    ON t.deleted_at IS NULL
   AND t.category_id IS NULL
   AND CASE
       WHEN t.budget_month IS NOT NULL THEN t.budget_month = b.period_start::DATE
       WHEN t.id = ANY(sqlc.arg(bills_in)::BIGINT[]) THEN TRUE
       WHEN t.id = ANY(sqlc.arg(bills_out)::BIGINT[]) THEN FALSE
       ELSE t.transaction_date >= (b.period_start::DATE::TIMESTAMP AT TIME ZONE 'America/Toronto')
        AND t.transaction_date < ((b.period_end::DATE + INTERVAL '1 day')::TIMESTAMP AT TIME ZONE 'America/Toronto')
   END
   AND (
       (b.household_id IS NOT NULL AND t.household_id = b.household_id)
       OR
       (b.user_id IS NOT NULL AND t.author_id = b.user_id AND t.household_id IS NULL)
   )
WHERE b.id = sqlc.arg(budget_id)::BIGINT
GROUP BY b.id;

-- name: ListUnmappedBudgetTransactions :many
SELECT
    t.id,
    t.transaction_date,
    t.description,
    ROUND(t.amount::NUMERIC, 2) AS amount,
    c.id AS category_id,
    c.code AS category_code,
    c.name AS category_name
FROM budget b
JOIN transaction t
    ON t.deleted_at IS NULL
   AND CASE
       WHEN t.budget_month IS NOT NULL THEN t.budget_month = b.period_start::DATE
       WHEN t.id = ANY(sqlc.arg(bills_in)::BIGINT[]) THEN TRUE
       WHEN t.id = ANY(sqlc.arg(bills_out)::BIGINT[]) THEN FALSE
       ELSE t.transaction_date >= (b.period_start::DATE::TIMESTAMP AT TIME ZONE 'America/Toronto')
        AND t.transaction_date < ((b.period_end::DATE + INTERVAL '1 day')::TIMESTAMP AT TIME ZONE 'America/Toronto')
   END
   AND (
       (b.household_id IS NOT NULL AND t.household_id = b.household_id)
       OR
       (b.user_id IS NOT NULL AND t.author_id = b.user_id AND t.household_id IS NULL)
   )
LEFT JOIN category c ON c.id = t.category_id
WHERE b.id = sqlc.arg(budget_id)::BIGINT
  AND NOT EXISTS (
      SELECT 1
      FROM budget_line_category blc
      WHERE blc.budget_id = b.id
        AND blc.category_id = t.category_id
  )
ORDER BY t.transaction_date ASC, t.id ASC;

-- name: ListDetailedBudgetTransactions :many
SELECT
    blc.budget_line_id,
    t.id,
    t.transaction_date,
    ROUND(t.amount::NUMERIC, 2) AS amount,
    t.description,
    t.notes,
    c.id AS category_id,
    c.code AS category_code,
    c.name AS category_name,
    u.id AS author_id,
    u.name AS author_name
FROM budget b
JOIN transaction t
    ON t.deleted_at IS NULL
   AND CASE
       WHEN t.budget_month IS NOT NULL THEN t.budget_month = b.period_start::DATE
       WHEN t.id = ANY(sqlc.arg(bills_in)::BIGINT[]) THEN TRUE
       WHEN t.id = ANY(sqlc.arg(bills_out)::BIGINT[]) THEN FALSE
       ELSE t.transaction_date >= (b.period_start::DATE::TIMESTAMP AT TIME ZONE 'America/Toronto')
        AND t.transaction_date < ((b.period_end::DATE + INTERVAL '1 day')::TIMESTAMP AT TIME ZONE 'America/Toronto')
   END
   AND (
       (b.household_id IS NOT NULL AND t.household_id = b.household_id)
       OR
       (b.user_id IS NOT NULL AND t.author_id = b.user_id AND t.household_id IS NULL)
   )
JOIN users u ON u.id = t.author_id
LEFT JOIN category c ON c.id = t.category_id
LEFT JOIN budget_line_category blc
    ON blc.budget_id = b.id
   AND blc.category_id = t.category_id
WHERE b.id = sqlc.arg(budget_id)::BIGINT
ORDER BY blc.budget_line_id ASC NULLS LAST, t.transaction_date ASC, t.id ASC;

-- WRITES

-- name: CreateHouseholdBudget :one
INSERT INTO budget (household_id, user_id, period_start, period_end, source_budget_id)
VALUES (
    sqlc.arg(household_id)::BIGINT,
    NULL,
    sqlc.arg(period_start)::DATE,
    sqlc.arg(period_end)::DATE,
    sqlc.narg(source_budget_id)::BIGINT
)
RETURNING *;

-- name: CreateUserBudget :one
INSERT INTO budget (household_id, user_id, period_start, period_end, source_budget_id)
VALUES (
    NULL,
    sqlc.arg(user_id)::BIGINT,
    sqlc.arg(period_start)::DATE,
    sqlc.arg(period_end)::DATE,
    sqlc.narg(source_budget_id)::BIGINT
)
RETURNING *;

-- name: CreateBudgetLine :one
INSERT INTO budget_line (budget_id, name, allocation_amount, sort_order)
VALUES (
    sqlc.arg(budget_id)::BIGINT,
    sqlc.arg(name)::VARCHAR,
    sqlc.arg(allocation_amount)::NUMERIC,
    sqlc.arg(sort_order)::INTEGER
)
RETURNING *;

-- name: CopyBudgetLine :one
INSERT INTO budget_line (budget_id, name, allocation_amount, sort_order)
SELECT sqlc.arg(budget_id)::BIGINT, name, allocation_amount - recurring_amount, sort_order
FROM budget_line WHERE id = sqlc.arg(source_id)::BIGINT
RETURNING *;

-- name: UpdateBudgetLine :one
UPDATE budget_line
SET
    name = CASE
        WHEN sqlc.arg(set_name)::bool THEN sqlc.arg(name)::VARCHAR
        ELSE name
    END,
    allocation_amount = CASE
        WHEN sqlc.arg(set_allocation_amount)::bool THEN sqlc.arg(allocation_amount)::NUMERIC
        ELSE allocation_amount
    END,
    -- Worked out again right after; until then it only has to fit.
    recurring_amount = CASE
        WHEN sqlc.arg(set_allocation_amount)::bool THEN LEAST(recurring_amount, sqlc.arg(allocation_amount)::NUMERIC)
        ELSE recurring_amount
    END,
    sort_order = CASE
        WHEN sqlc.arg(set_sort_order)::bool THEN sqlc.arg(sort_order)::INTEGER
        ELSE sort_order
    END,
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)::BIGINT
RETURNING *;

-- name: SetBudgetLineAmounts :exec
UPDATE budget_line
SET allocation_amount = sqlc.arg(allocation_amount)::NUMERIC, recurring_amount = sqlc.arg(recurring_amount)::NUMERIC,
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)::BIGINT;

-- name: DeleteBudgetLine :exec
DELETE FROM budget_line
WHERE id = sqlc.arg(id)::BIGINT;

-- name: DeleteBudgetLineCategories :exec
DELETE FROM budget_line_category
WHERE budget_line_id = sqlc.arg(budget_line_id)::BIGINT;

-- name: CreateBudgetLineCategory :exec
INSERT INTO budget_line_category (budget_id, budget_line_id, category_id)
VALUES (
    sqlc.arg(budget_id)::BIGINT,
    sqlc.arg(budget_line_id)::BIGINT,
    sqlc.arg(category_id)::BIGINT
);

-- ******************* transaction *******************
-- READS

-- name: GetTransactionById :one
SELECT * FROM transaction
WHERE id = $1;

-- name: GetTransactionsById :many
SELECT * FROM transaction
WHERE id = ANY(sqlc.arg(ids)::BIGINT[]);

-- name: GetTransactionByIdActive :one
SELECT * FROM transaction
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetTransactionsByIdActive :many
SELECT * FROM transaction
WHERE id = ANY(sqlc.arg(ids)::BIGINT[])
  AND deleted_at IS NULL;

-- name: GetTransactionsByIdWithDetails :many
SELECT
    sqlc.embed(t),
    u.id AS author_id,
    u.name AS author_name,
    h.id AS household_id,
    h.name AS household_name,
    c.id AS category_id,
    c.code AS category_code,
    c.name AS category_name,
    a.name AS account_name
FROM transaction t
JOIN users u ON u.id = t.author_id
LEFT JOIN household h ON h.id = t.household_id
LEFT JOIN category c ON c.id = t.category_id
LEFT JOIN account a ON a.id = t.account_id
WHERE t.id = ANY(sqlc.arg(ids)::BIGINT[])
  AND (sqlc.arg(include_deleted)::bool OR t.deleted_at IS NULL)
ORDER BY array_position(sqlc.arg(ids)::BIGINT[], t.id);

-- name: GetIdByTransactionId :one
SELECT id FROM transaction
WHERE transaction_id = $1;


-- name: ListTransactionsByHousehold :many
SELECT * FROM transaction
WHERE transaction_type=2 AND household_id = $1;

-- name: ListTransactions :many
SELECT
    sqlc.embed(t),
    u.id AS author_id,
    u.name AS author_name,
    h.id AS household_id,
    h.name AS household_name,
    c.id AS category_id,
    c.code AS category_code,
    c.name AS category_name,
    a.name AS account_name
FROM transaction t
JOIN users u ON u.id = t.author_id
LEFT JOIN household h ON h.id = t.household_id
LEFT JOIN category c ON c.id = t.category_id
LEFT JOIN account a ON a.id = t.account_id
WHERE
    (NOT sqlc.arg(only_deleted)::bool OR t.deleted_at IS NOT NULL)
    AND (sqlc.arg(include_deleted)::bool OR sqlc.arg(only_deleted)::bool OR t.deleted_at IS NULL)
    AND (sqlc.narg(author_id)::BIGINT IS NULL OR t.author_id = sqlc.narg(author_id)::BIGINT)
    AND (sqlc.narg(household_id)::BIGINT IS NULL OR t.household_id = sqlc.narg(household_id)::BIGINT)
    AND (sqlc.narg(account)::TEXT IS NULL OR lower(a.name) = lower(sqlc.narg(account)::TEXT))
    AND (sqlc.narg(from_date)::TIMESTAMPTZ IS NULL OR t.transaction_date >= sqlc.narg(from_date)::TIMESTAMPTZ)
    AND (sqlc.narg(to_date)::TIMESTAMPTZ IS NULL OR t.transaction_date <= sqlc.narg(to_date)::TIMESTAMPTZ)
    AND (
        sqlc.narg(search)::TEXT IS NULL
        OR t.description ILIKE '%' || sqlc.narg(search)::TEXT || '%'
        OR t.notes ILIKE '%' || sqlc.narg(search)::TEXT || '%'
    )
ORDER BY
    CASE WHEN sqlc.arg(sort)::TEXT = 'transaction_date' AND sqlc.arg(sort_order)::TEXT = 'asc' THEN t.transaction_date END ASC,
    CASE WHEN sqlc.arg(sort)::TEXT = 'transaction_date' AND sqlc.arg(sort_order)::TEXT = 'desc' THEN t.transaction_date END DESC,
    CASE WHEN sqlc.arg(sort)::TEXT = 'created_at' AND sqlc.arg(sort_order)::TEXT = 'asc' THEN t.created_at END ASC,
    CASE WHEN sqlc.arg(sort)::TEXT = 'created_at' AND sqlc.arg(sort_order)::TEXT = 'desc' THEN t.created_at END DESC,
    CASE WHEN sqlc.arg(sort)::TEXT = 'amount' AND sqlc.arg(sort_order)::TEXT = 'asc' THEN t.amount END ASC,
    CASE WHEN sqlc.arg(sort)::TEXT = 'amount' AND sqlc.arg(sort_order)::TEXT = 'desc' THEN t.amount END DESC,
    CASE WHEN sqlc.arg(sort)::TEXT = 'id' AND sqlc.arg(sort_order)::TEXT = 'asc' THEN t.id END ASC,
    CASE WHEN sqlc.arg(sort)::TEXT = 'id' AND sqlc.arg(sort_order)::TEXT = 'desc' THEN t.id END DESC,
    t.transaction_date DESC,
    t.id DESC
LIMIT sqlc.arg(result_limit)::INT
OFFSET sqlc.arg(result_offset)::INT;

-- WRITES

-- name: CreateTransaction :one
INSERT INTO transaction
(
    amount,
    category_id,
    description,
    transaction_date,
    transaction_id,
    author_id,
    household_id,
    notes,
    account_id,
    budget_month
)
VALUES
($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING *;

-- name: GetTransactionByIdForUpdate :one
SELECT * FROM transaction
WHERE id = sqlc.arg(id)::BIGINT
FOR UPDATE;

-- name: UpdateTransactionById :one
UPDATE
    transaction
SET
    amount = CASE
        WHEN sqlc.arg(set_amount)::bool THEN sqlc.arg(amount)::real
        ELSE amount
    END,
    author_id = CASE
        WHEN sqlc.arg(set_author_id)::bool THEN sqlc.arg(author_id)::BIGINT
        ELSE author_id
    END,
    category_id = CASE
        WHEN sqlc.arg(set_category_id)::bool THEN sqlc.narg(category_id)::BIGINT
        ELSE category_id
    END,
    description = CASE
        WHEN sqlc.arg(set_description)::bool THEN sqlc.narg(description)::text
        ELSE description
    END,
    transaction_date = CASE
        WHEN sqlc.arg(set_transaction_date)::bool THEN sqlc.narg(transaction_date)::timestamptz
        ELSE transaction_date
    END,
    notes = CASE
        WHEN sqlc.arg(set_notes)::bool THEN sqlc.narg(notes)::text
        ELSE notes
    END,
    household_id = CASE
        WHEN sqlc.arg(set_household_id)::bool THEN sqlc.narg(household_id)::BIGINT
        ELSE household_id
    END,
    account_id = CASE
        WHEN sqlc.arg(set_account_id)::bool THEN sqlc.narg(account_id)::BIGINT
        ELSE account_id
    END,
    budget_month = CASE
        WHEN sqlc.arg(set_budget_month)::bool THEN sqlc.narg(budget_month)::DATE
        ELSE budget_month
    END,
    transaction_id = $2
WHERE
    id = $1 RETURNING *;

-- name: SoftDeleteTransactionsById :many
UPDATE transaction
SET
    deleted_at = CURRENT_TIMESTAMP,
    deleted_by_user_id = sqlc.arg(deleted_by_user_id)::BIGINT,
    delete_reason = sqlc.narg(delete_reason)::TEXT,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ANY(sqlc.arg(ids)::BIGINT[])
  AND deleted_at IS NULL
RETURNING *;

-- name: RestoreTransactionsById :many
UPDATE transaction
SET
    deleted_at = NULL,
    deleted_by_user_id = NULL,
    delete_reason = NULL,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ANY(sqlc.arg(ids)::BIGINT[])
  AND deleted_at IS NOT NULL
RETURNING *;

-- ******************* users *******************
-- READS

-- name: GetUserDetailsByDiscordId :one
SELECT sqlc.embed(users), sqlc.embed(household) FROM users
JOIN household_user on users.id = household_user.user_id
JOIN household on household_user.household_id = household.id
WHERE users.discord_id = $1;

-- name: GetUserByDiscordId :one
SELECT * FROM users WHERE discord_id = $1;

-- name: GetUserById :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserByTelegramId :one
SELECT * FROM users WHERE telegram_id = $1;

-- name: GetUserByPhoneNumber :one
SELECT * FROM users WHERE phone_number = $1;

-- name: GetUserByWhatsappId :one
SELECT * FROM users WHERE whatsapp_id = $1;

-- name: ListUsers :many
SELECT * FROM users
ORDER BY name ASC, id ASC;

-- name: CreateUser :one
INSERT INTO users (discord_id, telegram_id, phone_number, whatsapp_id, name)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: UpdateUser :one
UPDATE users
SET
    discord_id = CASE
        WHEN sqlc.arg(set_discord_id)::bool THEN sqlc.narg(discord_id)::VARCHAR
        ELSE discord_id
    END,
    telegram_id = CASE
        WHEN sqlc.arg(set_telegram_id)::bool THEN sqlc.narg(telegram_id)::VARCHAR
        ELSE telegram_id
    END,
    phone_number = CASE
        WHEN sqlc.arg(set_phone_number)::bool THEN sqlc.narg(phone_number)::VARCHAR
        ELSE phone_number
    END,
    whatsapp_id = CASE
        WHEN sqlc.arg(set_whatsapp_id)::bool THEN sqlc.narg(whatsapp_id)::VARCHAR
        ELSE whatsapp_id
    END,
    name = CASE
        WHEN sqlc.arg(set_name)::bool THEN sqlc.arg(name)::VARCHAR
        ELSE name
    END,
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)::BIGINT
RETURNING *;

-- name: GetUserByDiscordAndHouseholdId :one
SELECT u.* FROM users u
JOIN household_user hu on hu.user_id = u.id
WHERE discord_id = $1 and hu.household_id = $2;

-- name: GetHouseholdById :one
SELECT * FROM household WHERE id = $1;

-- name: GetHouseholdByGuildId :one
SELECT * from household where guild_id = $1;

-- name: GetHouseholdByName :one
SELECT * FROM household WHERE name = $1;

-- name: ListHouseholds :many
SELECT * FROM household
ORDER BY name ASC, id ASC;

-- name: GetHouseholdUsers :many
SELECT u.* FROM users u
JOIN household_user hu on hu.user_id = u.id
WHERE hu.household_id = $1;

-- ******************* LLM *******************
-- Session
-- name: CreateLlmSession :one
INSERT INTO
    llm_session (user_id, source_id)
VALUES
    ($1, $2) RETURNING *;

-- name: GetActiveSessionBySourceId :one
SELECT
    *
FROM
    llm_session
WHERE
    source_id = $1
ORDER BY created_at DESC;

-- Messages
-- name: CreateLlmMessage :one
INSERT INTO
    llm_message (session_id, user_id, role, contents, parent_id)
VALUES
    ($1, $2, $3, $4, $5)
RETURNING id;

-- name: UpdateMessageContents :exec
UPDATE llm_message SET contents = $2 WHERE id = $1;


-- name: ListLlmMessagesBySessionId :many
SELECT
    sqlc.embed(m), sqlc.embed(u)
FROM
    llm_message m
JOIN
    users u on u.id = m.user_id
WHERE
    m.session_id = $1
ORDER BY
    m.created_at ASC;


-- ******************* sql metadata *******************

-- name: GetTableAndColumnMetadata :many
SELECT
  t.table_schema::text AS schema_name,
  t.table_name::text AS table_name,
  COALESCE(obj_description(pgc.oid, 'pg_class'), '')::text AS table_description,
  c.column_name::text AS column_name,
  c.data_type::text AS data_type,
  COALESCE(col_description(pgc.oid, c.ordinal_position), '')::text AS column_description,
  (c.is_nullable = 'YES')::boolean AS is_nullable,
  -- Check if part of any index
  EXISTS (
    SELECT 1
    FROM pg_catalog.pg_index i
    WHERE i.indrelid = pgc.oid
      AND c.ordinal_position = ANY(i.indkey)
  )::boolean AS is_indexed,
  -- Check if part of a unique index
  EXISTS (
    SELECT 1
    FROM pg_catalog.pg_index i
    WHERE i.indrelid = pgc.oid
      AND i.indisunique = true
      AND c.ordinal_position = ANY(i.indkey)
  )::boolean AS is_unique,
  -- 1. Foreign Key in format table.column
  COALESCE(
    (
      SELECT ta.relname || '.' || fa.attname
      FROM pg_catalog.pg_constraint con
      JOIN pg_catalog.pg_class ta ON con.confrelid = ta.oid
      JOIN pg_catalog.pg_attribute fa ON fa.attrelid = con.confrelid AND fa.attnum = ANY(con.confkey)
      WHERE con.conrelid = pgc.oid
        AND con.contype = 'f'
        AND c.ordinal_position = ANY(con.conkey)
      LIMIT 1
    ),
    ''
  )::text AS foreign_key_target,
  -- 3. Primary Key Identity
  EXISTS (
    SELECT 1
    FROM pg_catalog.pg_constraint con
    WHERE con.conrelid = pgc.oid
      AND con.contype = 'p'
      AND c.ordinal_position = ANY(con.conkey)
  )::boolean AS is_primary_key
FROM
  information_schema.tables t
  JOIN pg_catalog.pg_class pgc ON t.table_name = pgc.relname
  JOIN pg_catalog.pg_namespace pgn ON pgc.relnamespace = pgn.oid
  AND t.table_schema = pgn.nspname
  JOIN information_schema.columns c ON t.table_name = c.table_name
  AND t.table_schema = c.table_schema
WHERE
  t.table_schema = 'transactions'
  AND t.table_name = ANY(sqlc.arg(table_names)::TEXT[])
ORDER BY
  t.table_name,
  c.ordinal_position;

-- ******************* cash *******************
-- READS

-- name: ListCashAccounts :many
SELECT * FROM account WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY kind, name;

-- name: ListAccountReadings :many
SELECT sqlc.embed(r), d.amount AS adjustment, d.reason AS adjustment_reason
FROM account_reading r
JOIN account a ON a.id = r.account_id
LEFT JOIN account_adjustment d ON d.account_reading_id = r.id
WHERE a.user_id = sqlc.arg(user_id)::BIGINT
ORDER BY r.as_of, r.id;

-- name: ListAccountTransfers :many
SELECT * FROM account_transfer WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY transferred_at DESC, id DESC;

-- name: ListCheckpoints :many
SELECT * FROM transaction_checkpoint WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY id DESC;

-- name: ListIncomeSources :many
SELECT * FROM income_source WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY id;

-- name: ListPayrolls :many
SELECT p.income_source_id, p.retirement_percent::FLOAT8 AS retirement_percent, p.retirement_from, p.tax_at_source,
    p.withholding_scale::FLOAT8 AS withholding_scale, p.note
FROM payroll p
JOIN income_source s ON s.id = p.income_source_id
WHERE s.user_id = sqlc.arg(user_id)::BIGINT;

-- name: ListSalaryRates :many
SELECT r.* FROM salary_rate r
JOIN income_source s ON s.id = r.income_source_id
WHERE s.user_id = sqlc.arg(user_id)::BIGINT
ORDER BY r.effective_on;

-- name: ListMatchTiers :many
SELECT m.income_source_id, m.up_to_percent::FLOAT8 AS up_to_percent, m.rate::FLOAT8 AS rate FROM match_tier m
JOIN income_source s ON s.id = m.income_source_id
WHERE s.user_id = sqlc.arg(user_id)::BIGINT
ORDER BY m.up_to_percent;

-- name: ListPayDeductions :many
SELECT d.* FROM pay_deduction d
JOIN income_source s ON s.id = d.income_source_id
WHERE s.user_id = sqlc.arg(user_id)::BIGINT
ORDER BY lower(d.name);

-- name: ListUserPaycheques :many
SELECT p.* FROM paycheque p
JOIN income_source s ON s.id = p.income_source_id
WHERE s.user_id = sqlc.arg(user_id)::BIGINT
ORDER BY p.pay_on;

-- name: ListPlannedCosts :many
SELECT * FROM planned_cost WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY id;

-- name: ListRepeatingCosts :many
-- Every bill and subscription one budget owner's lines plan for, whoever added it.
SELECT * FROM planned_cost
WHERE every_count IS NOT NULL AND category_id IS NOT NULL
  AND (household_id = sqlc.narg(household_id)::BIGINT
       OR (household_id IS NULL AND user_id = sqlc.narg(user_id)::BIGINT))
ORDER BY id;

-- name: ListCostsAround :many
-- The costs of the owner of a budget, and of everyone who shares a household
-- with them or in it.
SELECT * FROM planned_cost
WHERE household_id = sqlc.narg(household_id)::BIGINT OR user_id = sqlc.narg(user_id)::BIGINT
   OR user_id IN (SELECT hu.user_id FROM household_user hu WHERE hu.household_id = sqlc.narg(household_id)::BIGINT)
   OR household_id IN (SELECT hu.household_id FROM household_user hu WHERE hu.user_id = sqlc.narg(user_id)::BIGINT)
ORDER BY id;

-- name: ListPossiblePayments :many
-- What may have paid the costs of some people: theirs or a household's around a
-- time, and all that is linked.
SELECT * FROM transaction
WHERE deleted_at IS NULL
  AND (((author_id = ANY(sqlc.arg(user_ids)::BIGINT[]) OR household_id = ANY(sqlc.arg(household_ids)::BIGINT[]))
        AND transaction_date >= sqlc.arg(since)::TIMESTAMPTZ AND transaction_date < sqlc.arg(until)::TIMESTAMPTZ)
       OR id = ANY(sqlc.arg(linked_ids)::BIGINT[]))
ORDER BY transaction_date, id;

-- name: ListOccurrences :many
SELECT * FROM planned_cost_occurrence WHERE planned_cost_id = ANY(sqlc.arg(ids)::BIGINT[]) ORDER BY planned_cost_id, due_on;

-- name: ListCostPayments :many
SELECT * FROM planned_cost_payment WHERE planned_cost_id = ANY(sqlc.arg(ids)::BIGINT[]) ORDER BY planned_cost_id, due_on, transaction_id;

-- name: ListUnlinked :many
SELECT * FROM planned_cost_unlinked WHERE planned_cost_id = ANY(sqlc.arg(ids)::BIGINT[]) ORDER BY planned_cost_id, transaction_id;

-- name: ListPlannedCostPrices :many
SELECT * FROM planned_cost_price WHERE planned_cost_id = ANY(sqlc.arg(ids)::BIGINT[]) ORDER BY planned_cost_id, starts_on;

-- name: ListLaterBudgets :many
SELECT b.* FROM budget b
WHERE b.period_start >= sqlc.arg(since)::DATE
  AND (b.user_id = sqlc.arg(user_id)::BIGINT OR b.household_id IN (
      SELECT hu.household_id FROM household_user hu WHERE hu.user_id = sqlc.arg(user_id)::BIGINT
  ))
ORDER BY b.period_start, b.id
FOR UPDATE;

-- name: ListBudgetOwners :many
-- Owners who have budgeted by this day, so a missing month can be named.
SELECT DISTINCT b.household_id, COALESCE(h.name, 'personal')::VARCHAR AS name
FROM budget b
LEFT JOIN household h ON h.id = b.household_id
WHERE (b.user_id = sqlc.arg(user_id)::BIGINT OR b.household_id = ANY(sqlc.arg(household_ids)::BIGINT[]))
  AND b.period_start <= sqlc.arg(today)::DATE
ORDER BY b.household_id NULLS LAST;

-- name: ListCashTransactions :many
SELECT * FROM transaction
WHERE deleted_at IS NULL
  AND ((
      (author_id = sqlc.arg(user_id)::BIGINT OR household_id = ANY(sqlc.arg(household_ids)::BIGINT[]))
      AND (transaction_date >= sqlc.arg(since)::TIMESTAMPTZ OR budget_month >= sqlc.arg(since)::TIMESTAMPTZ::DATE)
  ) OR id = ANY(sqlc.arg(linked_ids)::BIGINT[])
    OR (author_id = sqlc.arg(user_id)::BIGINT AND account_id IS NOT NULL))
ORDER BY transaction_date, id;

-- name: ListPaidElsewhere :many
SELECT p.transaction_id FROM planned_cost_payment p JOIN planned_cost c ON c.id = p.planned_cost_id
WHERE p.transaction_id = ANY(sqlc.arg(ids)::BIGINT[]) AND c.user_id <> sqlc.arg(user_id)::BIGINT;

-- name: ListOwnTransactions :many
SELECT * FROM transaction
WHERE deleted_at IS NULL AND author_id = sqlc.arg(user_id)::BIGINT AND transaction_date >= sqlc.arg(since)::TIMESTAMPTZ
ORDER BY transaction_date, id;

-- name: FindCashTransaction :one
SELECT * FROM transaction t
WHERE t.id = sqlc.arg(id)::BIGINT AND t.deleted_at IS NULL
  AND (t.author_id = sqlc.arg(user_id)::BIGINT OR t.household_id IN (
      SELECT hu.household_id FROM household_user hu WHERE hu.user_id = sqlc.arg(user_id)::BIGINT
  ));

-- name: IsHouseholdMember :one
SELECT EXISTS (
    SELECT 1 FROM household_user
    WHERE user_id = sqlc.arg(user_id)::BIGINT AND household_id = sqlc.arg(household_id)::BIGINT
);

-- name: GetCashSettings :one
SELECT * FROM cash_settings WHERE user_id = sqlc.arg(user_id)::BIGINT;

-- WRITES

-- name: LockCashAccounts :exec
SELECT id FROM account WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY id FOR NO KEY UPDATE;

-- name: LockIncomeSources :exec
SELECT id FROM income_source WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY id FOR NO KEY UPDATE;

-- name: LockPlannedCosts :exec
SELECT id FROM planned_cost WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY id FOR NO KEY UPDATE;

-- The settings row may not exist yet, so its owner stands in for it.
-- name: LockCashSettings :exec
SELECT id FROM users WHERE id = sqlc.arg(user_id)::BIGINT FOR NO KEY UPDATE;

-- name: InsertCashAccount :one
INSERT INTO account (user_id, name, kind, payment_day, parent_account_id)
VALUES (sqlc.arg(user_id)::BIGINT, sqlc.arg(name)::VARCHAR, sqlc.arg(kind)::VARCHAR, sqlc.narg(payment_day)::SMALLINT, sqlc.narg(parent_account_id)::BIGINT)
RETURNING *;

-- name: UpdateCashAccount :execrows
UPDATE account SET name = sqlc.arg(name)::VARCHAR, payment_day = sqlc.narg(payment_day)::SMALLINT,
    closed_on = sqlc.narg(closed_on)::DATE, updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)::BIGINT AND user_id = sqlc.arg(user_id)::BIGINT;

-- name: InsertAccountReading :execrows
INSERT INTO account_reading (account_id, kind, amount, as_of, source)
SELECT a.id, sqlc.arg(kind)::VARCHAR, sqlc.arg(amount)::NUMERIC, sqlc.arg(as_of)::TIMESTAMPTZ, sqlc.arg(source)::VARCHAR
FROM account a
WHERE a.id = sqlc.arg(account_id)::BIGINT AND a.user_id = sqlc.arg(user_id)::BIGINT;

-- name: SaveAccountAdjustment :execrows
INSERT INTO account_adjustment (account_reading_id, amount, reason)
SELECT r.id, sqlc.arg(amount)::NUMERIC, sqlc.arg(reason)::TEXT
FROM account_reading r JOIN account a ON a.id = r.account_id
WHERE r.id = sqlc.arg(id)::BIGINT AND a.user_id = sqlc.arg(user_id)::BIGINT
ON CONFLICT (account_reading_id) DO UPDATE
SET amount = EXCLUDED.amount, reason = EXCLUDED.reason, updated_at = clock_timestamp();

-- name: DeleteAccountAdjustment :execrows
DELETE FROM account_adjustment d USING account_reading r, account a
WHERE d.account_reading_id = r.id AND a.id = r.account_id
  AND r.id = sqlc.arg(id)::BIGINT AND a.user_id = sqlc.arg(user_id)::BIGINT;

-- name: InsertAccountTransfer :one
INSERT INTO account_transfer (user_id, from_account_id, to_account_id, amount, transferred_at, paycheque_id, notes)
VALUES (sqlc.arg(user_id)::BIGINT, sqlc.arg(from_account_id)::BIGINT, sqlc.arg(to_account_id)::BIGINT,
    sqlc.arg(amount)::NUMERIC, sqlc.arg(transferred_at)::TIMESTAMPTZ, sqlc.narg(paycheque_id)::BIGINT, sqlc.arg(notes)::TEXT)
RETURNING *;

-- name: DeleteAccountTransfer :execrows
DELETE FROM account_transfer WHERE id = sqlc.arg(id)::BIGINT AND user_id = sqlc.arg(user_id)::BIGINT;

-- name: InsertCheckpoint :exec
INSERT INTO transaction_checkpoint (user_id, complete_through)
VALUES (sqlc.arg(user_id)::BIGINT, sqlc.arg(complete_through)::DATE);

-- name: InsertIncomeSource :one
INSERT INTO income_source (user_id, name, frequency, anchor_on, second_day, fixed_net, ends_on)
VALUES (sqlc.arg(user_id)::BIGINT, sqlc.arg(name)::VARCHAR, sqlc.arg(frequency)::VARCHAR,
    sqlc.arg(anchor_on)::DATE, sqlc.narg(second_day)::SMALLINT, sqlc.narg(fixed_net)::NUMERIC, sqlc.narg(ends_on)::DATE)
RETURNING *;

-- name: UpdateIncomeSource :execrows
UPDATE income_source
SET name = sqlc.arg(name)::VARCHAR, frequency = sqlc.arg(frequency)::VARCHAR, anchor_on = sqlc.arg(anchor_on)::DATE,
    second_day = sqlc.narg(second_day)::SMALLINT, fixed_net = sqlc.narg(fixed_net)::NUMERIC, ends_on = sqlc.narg(ends_on)::DATE,
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)::BIGINT AND user_id = sqlc.arg(user_id)::BIGINT;

-- The source belongs to the user and is locked in this transaction. Rows that
-- stay as they are keep the day they were changed.
-- name: SavePayroll :exec
INSERT INTO payroll (income_source_id, retirement_percent, retirement_from, tax_at_source, withholding_scale, note)
VALUES (sqlc.arg(income_source_id)::BIGINT, sqlc.arg(retirement_percent)::FLOAT8, sqlc.narg(retirement_from)::DATE,
    sqlc.arg(tax_at_source)::BOOLEAN, sqlc.arg(withholding_scale)::FLOAT8, sqlc.arg(note)::TEXT)
ON CONFLICT (income_source_id) DO UPDATE
SET retirement_percent = EXCLUDED.retirement_percent, retirement_from = EXCLUDED.retirement_from,
    tax_at_source = EXCLUDED.tax_at_source, withholding_scale = EXCLUDED.withholding_scale, note = EXCLUDED.note,
    updated_at = CURRENT_TIMESTAMP;

-- name: DeleteSalaryRates :exec
DELETE FROM salary_rate WHERE income_source_id = sqlc.arg(income_source_id)::BIGINT AND NOT (effective_on = ANY(sqlc.arg(keep)::DATE[]));

-- name: SaveSalaryRate :exec
INSERT INTO salary_rate (income_source_id, effective_on, annual, note) VALUES ($1, $2, $3, $4)
ON CONFLICT (income_source_id, effective_on) DO UPDATE
SET annual = EXCLUDED.annual, note = EXCLUDED.note, updated_at = CURRENT_TIMESTAMP
WHERE (salary_rate.annual, salary_rate.note) IS DISTINCT FROM (EXCLUDED.annual, EXCLUDED.note);

-- name: DeleteMatchTiers :exec
DELETE FROM match_tier WHERE income_source_id = sqlc.arg(income_source_id)::BIGINT AND NOT (up_to_percent = ANY(sqlc.arg(keep)::FLOAT8[]));

-- name: SaveMatchTier :exec
INSERT INTO match_tier (income_source_id, up_to_percent, rate)
VALUES (sqlc.arg(income_source_id)::BIGINT, sqlc.arg(up_to_percent)::FLOAT8, sqlc.arg(rate)::FLOAT8)
ON CONFLICT (income_source_id, up_to_percent) DO UPDATE SET rate = EXCLUDED.rate, updated_at = CURRENT_TIMESTAMP
WHERE match_tier.rate <> EXCLUDED.rate;

-- name: DeletePayDeductions :exec
DELETE FROM pay_deduction WHERE income_source_id = sqlc.arg(income_source_id)::BIGINT AND NOT (name = ANY(sqlc.arg(keep)::VARCHAR[]));

-- name: SavePayDeduction :exec
INSERT INTO pay_deduction (income_source_id, name, per_pay, note) VALUES ($1, $2, $3, $4)
ON CONFLICT (income_source_id, name) DO UPDATE
SET per_pay = EXCLUDED.per_pay, note = EXCLUDED.note, updated_at = CURRENT_TIMESTAMP
WHERE (pay_deduction.per_pay, pay_deduction.note) IS DISTINCT FROM (EXCLUDED.per_pay, EXCLUDED.note);

-- name: SavePaycheque :execrows
INSERT INTO paycheque (income_source_id, pay_on, origin, expected_amount, gross_amount, received_at, received_amount, waiting_as_of)
SELECT s.id, sqlc.arg(pay_on)::DATE, sqlc.arg(origin)::VARCHAR, sqlc.narg(expected_amount)::NUMERIC,
    sqlc.narg(gross_amount)::NUMERIC, sqlc.narg(received_at)::TIMESTAMPTZ, sqlc.narg(received_amount)::NUMERIC, sqlc.narg(waiting_as_of)::TIMESTAMPTZ
FROM income_source s
WHERE s.id = sqlc.arg(income_source_id)::BIGINT AND s.user_id = sqlc.arg(user_id)::BIGINT
ON CONFLICT (income_source_id, pay_on) DO UPDATE
SET origin = EXCLUDED.origin, expected_amount = EXCLUDED.expected_amount, gross_amount = EXCLUDED.gross_amount, received_at = EXCLUDED.received_at,
    received_amount = EXCLUDED.received_amount, waiting_as_of = EXCLUDED.waiting_as_of, updated_at = CURRENT_TIMESTAMP;

-- name: DeletePaycheque :exec
DELETE FROM paycheque p USING income_source s
WHERE s.id = p.income_source_id AND s.user_id = sqlc.arg(user_id)::BIGINT
  AND s.id = sqlc.arg(income_source_id)::BIGINT AND p.pay_on = sqlc.arg(pay_on)::DATE;

-- name: InsertPlannedCost :one
INSERT INTO planned_cost (user_id, name, statement_pattern, kind, varies, first_due_on, every_count, every_unit, save_up, save_from, ends_on,
    category_id, household_id, paid_from_account_id, pocket_id, budget_month_offset, notes)
VALUES (sqlc.arg(user_id)::BIGINT, sqlc.arg(name)::VARCHAR, sqlc.narg(statement_pattern)::VARCHAR, sqlc.arg(kind)::VARCHAR,
    sqlc.arg(varies)::BOOLEAN, sqlc.arg(first_due_on)::DATE, sqlc.narg(every_count)::INTEGER, sqlc.narg(every_unit)::VARCHAR,
    sqlc.narg(save_up)::BOOLEAN, sqlc.narg(save_from)::DATE, sqlc.narg(ends_on)::DATE, sqlc.narg(category_id)::BIGINT,
    sqlc.narg(household_id)::BIGINT, sqlc.narg(paid_from_account_id)::BIGINT, sqlc.narg(pocket_id)::BIGINT,
    sqlc.arg(budget_month_offset)::SMALLINT, sqlc.arg(notes)::TEXT)
RETURNING *;

-- name: UpdatePlannedCost :execrows
UPDATE planned_cost
SET name = sqlc.arg(name)::VARCHAR, statement_pattern = sqlc.narg(statement_pattern)::VARCHAR, kind = sqlc.arg(kind)::VARCHAR,
    varies = sqlc.arg(varies)::BOOLEAN, first_due_on = sqlc.arg(first_due_on)::DATE,
    every_count = sqlc.narg(every_count)::INTEGER, every_unit = sqlc.narg(every_unit)::VARCHAR,
    save_up = sqlc.narg(save_up)::BOOLEAN, ends_on = sqlc.narg(ends_on)::DATE,
    category_id = sqlc.narg(category_id)::BIGINT, household_id = sqlc.narg(household_id)::BIGINT,
    paid_from_account_id = sqlc.narg(paid_from_account_id)::BIGINT, pocket_id = sqlc.narg(pocket_id)::BIGINT,
    save_from = sqlc.narg(save_from)::DATE,
    budget_month_offset = sqlc.arg(budget_month_offset)::SMALLINT,
    notes = sqlc.arg(notes)::TEXT, updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)::BIGINT AND user_id = sqlc.arg(user_id)::BIGINT;

-- The cost has just been written by its owner in this transaction. Prices that
-- stay keep the day they were added.
-- name: DeletePlannedCostPrices :exec
DELETE FROM planned_cost_price WHERE planned_cost_id = sqlc.arg(id)::BIGINT AND NOT (starts_on = ANY(sqlc.arg(keep)::DATE[]));

-- name: SavePlannedCostPrice :exec
INSERT INTO planned_cost_price (planned_cost_id, starts_on, amount) VALUES ($1, $2, $3)
ON CONFLICT (planned_cost_id, starts_on) DO UPDATE SET amount = EXCLUDED.amount, updated_at = CURRENT_TIMESTAMP
WHERE planned_cost_price.amount <> EXCLUDED.amount;

-- name: SaveOccurrence :execrows
INSERT INTO planned_cost_occurrence (planned_cost_id, due_on, moved_to, amount, status)
SELECT c.id, sqlc.arg(due_on)::DATE, sqlc.narg(moved_to)::DATE, sqlc.narg(amount)::NUMERIC, sqlc.arg(status)::VARCHAR
FROM planned_cost c
WHERE c.id = sqlc.arg(planned_cost_id)::BIGINT AND c.user_id = sqlc.arg(user_id)::BIGINT
ON CONFLICT (planned_cost_id, due_on) DO UPDATE
SET moved_to = EXCLUDED.moved_to, amount = EXCLUDED.amount, status = EXCLUDED.status, updated_at = CURRENT_TIMESTAMP;

-- The due date has just been written by its owner in this transaction.
-- name: DeleteCostPayments :exec
DELETE FROM planned_cost_payment
WHERE planned_cost_id = sqlc.arg(planned_cost_id)::BIGINT AND due_on = sqlc.arg(due_on)::DATE
  AND NOT (transaction_id = ANY(sqlc.arg(keep)::BIGINT[]));

-- name: InsertCostPayment :exec
INSERT INTO planned_cost_payment (transaction_id, planned_cost_id, due_on)
SELECT sqlc.arg(transaction_id)::BIGINT, sqlc.arg(planned_cost_id)::BIGINT, sqlc.arg(due_on)::DATE
WHERE NOT EXISTS (
    SELECT 1 FROM planned_cost_payment p
    WHERE p.transaction_id = sqlc.arg(transaction_id)::BIGINT AND p.planned_cost_id = sqlc.arg(planned_cost_id)::BIGINT
      AND p.due_on = sqlc.arg(due_on)::DATE
);

-- name: SaveUnlinked :exec
INSERT INTO planned_cost_unlinked (planned_cost_id, transaction_id)
SELECT c.id, sqlc.arg(transaction_id)::BIGINT FROM planned_cost c
WHERE c.id = sqlc.arg(planned_cost_id)::BIGINT AND c.user_id = sqlc.arg(user_id)::BIGINT
ON CONFLICT DO NOTHING;

-- name: DeleteUnlinked :exec
DELETE FROM planned_cost_unlinked u USING planned_cost c
WHERE c.id = u.planned_cost_id AND c.user_id = sqlc.arg(user_id)::BIGINT
  AND c.id = sqlc.arg(planned_cost_id)::BIGINT AND u.transaction_id = sqlc.arg(transaction_id)::BIGINT;

-- name: DeleteOccurrence :exec
DELETE FROM planned_cost_occurrence o USING planned_cost c
WHERE c.id = o.planned_cost_id AND c.user_id = sqlc.arg(user_id)::BIGINT
  AND c.id = sqlc.arg(planned_cost_id)::BIGINT AND o.due_on = sqlc.arg(due_on)::DATE;

-- name: SaveCashSettings :exec
INSERT INTO cash_settings (user_id, cushion_amount, upcoming_costs_days, transactions_stale_after_days, bank_check_every_days, auto_save_min_interval_months, auto_save_min_amount)
VALUES (sqlc.arg(user_id)::BIGINT, sqlc.arg(cushion_amount)::NUMERIC, sqlc.arg(upcoming_costs_days)::INTEGER, sqlc.arg(transactions_stale_after_days)::INTEGER,
    sqlc.arg(bank_check_every_days)::INTEGER, sqlc.arg(auto_save_min_interval_months)::INTEGER, sqlc.arg(auto_save_min_amount)::NUMERIC)
ON CONFLICT (user_id) DO UPDATE
SET cushion_amount = EXCLUDED.cushion_amount, upcoming_costs_days = EXCLUDED.upcoming_costs_days, transactions_stale_after_days = EXCLUDED.transactions_stale_after_days,
    bank_check_every_days = EXCLUDED.bank_check_every_days, auto_save_min_interval_months = EXCLUDED.auto_save_min_interval_months, auto_save_min_amount = EXCLUDED.auto_save_min_amount, updated_at = CURRENT_TIMESTAMP;

-- ******************* budget history *******************

-- name: InsertBudgetChange :one
INSERT INTO budget_change (budget_id, kind, before_lines, after_lines, reason, actor)
VALUES (sqlc.arg(budget_id)::BIGINT, sqlc.arg(kind)::VARCHAR, sqlc.arg(before_lines)::JSONB,
    sqlc.arg(after_lines)::JSONB, sqlc.arg(reason)::TEXT, sqlc.arg(actor)::TEXT)
RETURNING *;

-- name: ListBudgetChanges :many
SELECT * FROM budget_change WHERE budget_id = sqlc.arg(budget_id)::BIGINT ORDER BY id DESC;
