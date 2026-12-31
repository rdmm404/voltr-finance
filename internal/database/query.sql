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
   AND t.transaction_date >= (b.period_start::DATE::TIMESTAMP AT TIME ZONE 'America/Toronto')
   AND t.transaction_date < ((b.period_end::DATE + INTERVAL '1 day')::TIMESTAMP AT TIME ZONE 'America/Toronto')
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
   AND t.transaction_date >= (b.period_start::DATE::TIMESTAMP AT TIME ZONE 'America/Toronto')
   AND t.transaction_date < ((b.period_end::DATE + INTERVAL '1 day')::TIMESTAMP AT TIME ZONE 'America/Toronto')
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
   AND t.transaction_date >= (b.period_start::DATE::TIMESTAMP AT TIME ZONE 'America/Toronto')
   AND t.transaction_date < ((b.period_end::DATE + INTERVAL '1 day')::TIMESTAMP AT TIME ZONE 'America/Toronto')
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
   AND t.transaction_date >= (b.period_start::DATE::TIMESTAMP AT TIME ZONE 'America/Toronto')
   AND t.transaction_date < ((b.period_end::DATE + INTERVAL '1 day')::TIMESTAMP AT TIME ZONE 'America/Toronto')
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
    account_id
)
VALUES
($1, $2, $3, $4, $5, $6, $7, $8, $9)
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
SELECT * FROM account_transfer WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY transferred_on DESC, id DESC;

-- name: ListCheckpoints :many
SELECT * FROM transaction_checkpoint WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY id DESC;

-- name: ListIncomeSources :many
SELECT * FROM income_source WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY id;

-- name: ListUserPaycheques :many
SELECT sqlc.embed(p), t.transferred_on AS moved_on, t.amount AS moved_amount FROM paycheque p
JOIN income_source s ON s.id = p.income_source_id
LEFT JOIN account_transfer t ON t.id = p.set_aside_transfer_id
WHERE s.user_id = sqlc.arg(user_id)::BIGINT
ORDER BY p.pay_on;

-- name: ListUserSetAsideRules :many
SELECT r.* FROM set_aside_rule r
JOIN income_source s ON s.id = r.income_source_id
WHERE s.user_id = sqlc.arg(user_id)::BIGINT
ORDER BY r.id;

-- name: ListPlannedCosts :many
SELECT * FROM planned_cost WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY id;

-- name: ListRepeatingCosts :many
-- Every bill and subscription one budget owner's lines plan for, whoever added it.
SELECT * FROM planned_cost
WHERE every_count IS NOT NULL AND category_id IS NOT NULL
  AND (household_id = sqlc.narg(household_id)::BIGINT
       OR (household_id IS NULL AND user_id = sqlc.narg(user_id)::BIGINT))
ORDER BY id;

-- name: ListOccurrences :many
SELECT * FROM planned_cost_occurrence WHERE planned_cost_id = ANY(sqlc.arg(ids)::BIGINT[]) ORDER BY planned_cost_id, due_on;

-- name: ListPlannedCostNames :many
SELECT * FROM planned_cost_name WHERE planned_cost_id = ANY(sqlc.arg(ids)::BIGINT[]) ORDER BY planned_cost_id, name;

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
      AND transaction_date >= sqlc.arg(since)::TIMESTAMPTZ
  ) OR id = ANY(sqlc.arg(linked_ids)::BIGINT[])
    OR (author_id = sqlc.arg(user_id)::BIGINT AND account_id IS NOT NULL))
ORDER BY transaction_date, id;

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
INSERT INTO account (user_id, name, kind, payment_day)
VALUES (sqlc.arg(user_id)::BIGINT, sqlc.arg(name)::VARCHAR, sqlc.arg(kind)::VARCHAR, sqlc.narg(payment_day)::SMALLINT)
RETURNING *;

-- name: UpdateCashAccount :execrows
UPDATE account SET name = sqlc.arg(name)::VARCHAR, payment_day = sqlc.narg(payment_day)::SMALLINT,
    closed_on = sqlc.narg(closed_on)::DATE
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
SET amount = EXCLUDED.amount, reason = EXCLUDED.reason, recorded_at = clock_timestamp();

-- name: DeleteAccountAdjustment :execrows
DELETE FROM account_adjustment d USING account_reading r, account a
WHERE d.account_reading_id = r.id AND a.id = r.account_id
  AND r.id = sqlc.arg(id)::BIGINT AND a.user_id = sqlc.arg(user_id)::BIGINT;

-- name: InsertAccountTransfer :one
INSERT INTO account_transfer (user_id, from_account_id, to_account_id, amount, transferred_on, transferred_at, notes)
VALUES (sqlc.arg(user_id)::BIGINT, sqlc.arg(from_account_id)::BIGINT, sqlc.arg(to_account_id)::BIGINT,
    sqlc.arg(amount)::NUMERIC, sqlc.arg(transferred_on)::DATE, sqlc.narg(transferred_at)::TIMESTAMPTZ, sqlc.arg(notes)::TEXT)
RETURNING *;

-- name: DeleteAccountTransfer :execrows
DELETE FROM account_transfer WHERE id = sqlc.arg(id)::BIGINT AND user_id = sqlc.arg(user_id)::BIGINT;

-- name: InsertCheckpoint :exec
INSERT INTO transaction_checkpoint (user_id, complete_through)
VALUES (sqlc.arg(user_id)::BIGINT, sqlc.arg(complete_through)::DATE);

-- name: InsertIncomeSource :one
INSERT INTO income_source (user_id, name, pattern, anchor_on, second_day, amount, ends_on)
VALUES (sqlc.arg(user_id)::BIGINT, sqlc.arg(name)::VARCHAR, sqlc.arg(pattern)::VARCHAR,
    sqlc.arg(anchor_on)::DATE, sqlc.narg(second_day)::SMALLINT, sqlc.arg(amount)::NUMERIC, sqlc.narg(ends_on)::DATE)
RETURNING *;

-- name: UpdateIncomeSource :execrows
UPDATE income_source
SET name = sqlc.arg(name)::VARCHAR, pattern = sqlc.arg(pattern)::VARCHAR, anchor_on = sqlc.arg(anchor_on)::DATE,
    second_day = sqlc.narg(second_day)::SMALLINT, amount = sqlc.arg(amount)::NUMERIC, ends_on = sqlc.narg(ends_on)::DATE
WHERE id = sqlc.arg(id)::BIGINT AND user_id = sqlc.arg(user_id)::BIGINT;

-- name: SavePaycheque :execrows
INSERT INTO paycheque (income_source_id, pay_on, origin, expected_amount, received_on, received_at,
    received_amount, set_aside_amount, set_aside_transfer_id, waiting_as_of)
SELECT s.id, sqlc.arg(pay_on)::DATE, sqlc.arg(origin)::VARCHAR, sqlc.narg(expected_amount)::NUMERIC,
    sqlc.narg(received_on)::DATE, sqlc.narg(received_at)::TIMESTAMPTZ, sqlc.narg(received_amount)::NUMERIC,
    sqlc.narg(set_aside_amount)::NUMERIC, sqlc.narg(set_aside_transfer_id)::BIGINT,
    sqlc.narg(waiting_as_of)::TIMESTAMPTZ
FROM income_source s
WHERE s.id = sqlc.arg(income_source_id)::BIGINT AND s.user_id = sqlc.arg(user_id)::BIGINT
ON CONFLICT (income_source_id, pay_on) DO UPDATE
SET origin = EXCLUDED.origin, expected_amount = EXCLUDED.expected_amount, received_on = EXCLUDED.received_on,
    received_at = EXCLUDED.received_at, received_amount = EXCLUDED.received_amount,
    set_aside_amount = EXCLUDED.set_aside_amount, set_aside_transfer_id = EXCLUDED.set_aside_transfer_id,
    waiting_as_of = EXCLUDED.waiting_as_of,
    updated_at = CURRENT_TIMESTAMP;

-- name: DeletePaycheque :exec
DELETE FROM paycheque p USING income_source s
WHERE s.id = p.income_source_id AND s.user_id = sqlc.arg(user_id)::BIGINT
  AND s.id = sqlc.arg(income_source_id)::BIGINT AND p.pay_on = sqlc.arg(pay_on)::DATE;

-- name: InsertSetAsideRule :one
INSERT INTO set_aside_rule (income_source_id, pay_of_month, amount, starts_on, ends_on)
SELECT s.id, sqlc.narg(pay_of_month)::SMALLINT, sqlc.narg(amount)::NUMERIC,
    sqlc.arg(starts_on)::DATE, sqlc.narg(ends_on)::DATE
FROM income_source s
WHERE s.id = sqlc.arg(income_source_id)::BIGINT AND s.user_id = sqlc.arg(user_id)::BIGINT
RETURNING *;

-- name: EndSetAsideRule :execrows
UPDATE set_aside_rule r SET ends_on = sqlc.arg(ends_on)::DATE
FROM income_source s
WHERE s.id = r.income_source_id AND s.user_id = sqlc.arg(user_id)::BIGINT AND r.id = sqlc.arg(id)::BIGINT;

-- name: InsertPlannedCost :one
INSERT INTO planned_cost (user_id, name, kind, amount, varies, first_due_on, every_count, every_unit, save_up, ends_on,
    category_id, household_id, paid_from_account_id, budget_month_offset, notes)
VALUES (sqlc.arg(user_id)::BIGINT, sqlc.arg(name)::VARCHAR, sqlc.arg(kind)::VARCHAR, sqlc.arg(amount)::NUMERIC,
    sqlc.arg(varies)::BOOLEAN, sqlc.arg(first_due_on)::DATE, sqlc.narg(every_count)::INTEGER, sqlc.narg(every_unit)::VARCHAR,
    sqlc.narg(save_up)::BOOLEAN, sqlc.narg(ends_on)::DATE, sqlc.narg(category_id)::BIGINT,
    sqlc.narg(household_id)::BIGINT, sqlc.narg(paid_from_account_id)::BIGINT,
    sqlc.arg(budget_month_offset)::SMALLINT, sqlc.arg(notes)::TEXT)
RETURNING *;

-- name: UpdatePlannedCost :execrows
UPDATE planned_cost
SET name = sqlc.arg(name)::VARCHAR, kind = sqlc.arg(kind)::VARCHAR, amount = sqlc.arg(amount)::NUMERIC,
    varies = sqlc.arg(varies)::BOOLEAN, first_due_on = sqlc.arg(first_due_on)::DATE,
    every_count = sqlc.narg(every_count)::INTEGER, every_unit = sqlc.narg(every_unit)::VARCHAR,
    save_up = sqlc.narg(save_up)::BOOLEAN, ends_on = sqlc.narg(ends_on)::DATE,
    category_id = sqlc.narg(category_id)::BIGINT, household_id = sqlc.narg(household_id)::BIGINT,
    paid_from_account_id = sqlc.narg(paid_from_account_id)::BIGINT,
    budget_month_offset = sqlc.arg(budget_month_offset)::SMALLINT,
    notes = sqlc.arg(notes)::TEXT
WHERE id = sqlc.arg(id)::BIGINT AND user_id = sqlc.arg(user_id)::BIGINT;

-- The cost has just been written by its owner in this transaction.
-- name: DeletePlannedCostNames :exec
DELETE FROM planned_cost_name WHERE planned_cost_id = sqlc.arg(id)::BIGINT;

-- name: InsertPlannedCostName :exec
INSERT INTO planned_cost_name (planned_cost_id, name) VALUES ($1, $2);

-- name: DeletePlannedCostPrices :exec
DELETE FROM planned_cost_price WHERE planned_cost_id = sqlc.arg(id)::BIGINT;

-- name: InsertPlannedCostPrice :exec
INSERT INTO planned_cost_price (planned_cost_id, starts_on, amount) VALUES ($1, $2, $3);

-- name: SaveOccurrence :execrows
INSERT INTO planned_cost_occurrence (planned_cost_id, due_on, moved_to, amount, status, paid_on, paid_at,
    paid_from_account_id, transaction_id)
SELECT c.id, sqlc.arg(due_on)::DATE, sqlc.narg(moved_to)::DATE, sqlc.narg(amount)::NUMERIC, sqlc.arg(status)::VARCHAR,
    sqlc.narg(paid_on)::DATE, sqlc.narg(paid_at)::TIMESTAMPTZ, sqlc.narg(paid_from_account_id)::BIGINT,
    sqlc.narg(transaction_id)::BIGINT
FROM planned_cost c
WHERE c.id = sqlc.arg(planned_cost_id)::BIGINT AND c.user_id = sqlc.arg(user_id)::BIGINT
ON CONFLICT (planned_cost_id, due_on) DO UPDATE
SET moved_to = EXCLUDED.moved_to, amount = EXCLUDED.amount, status = EXCLUDED.status, paid_on = EXCLUDED.paid_on,
    paid_at = EXCLUDED.paid_at, paid_from_account_id = EXCLUDED.paid_from_account_id,
    transaction_id = EXCLUDED.transaction_id, updated_at = CURRENT_TIMESTAMP;

-- name: DeleteOccurrence :exec
DELETE FROM planned_cost_occurrence o USING planned_cost c
WHERE c.id = o.planned_cost_id AND c.user_id = sqlc.arg(user_id)::BIGINT
  AND c.id = sqlc.arg(planned_cost_id)::BIGINT AND o.due_on = sqlc.arg(due_on)::DATE;

-- name: SaveCashSettings :exec
INSERT INTO cash_settings (user_id, cushion, horizon_days, max_age_days, check_days, save_from_months)
VALUES (sqlc.arg(user_id)::BIGINT, sqlc.arg(cushion)::NUMERIC, sqlc.arg(horizon_days)::INTEGER, sqlc.arg(max_age_days)::INTEGER,
    sqlc.arg(check_days)::INTEGER, sqlc.arg(save_from_months)::INTEGER)
ON CONFLICT (user_id) DO UPDATE
SET cushion = EXCLUDED.cushion, horizon_days = EXCLUDED.horizon_days, max_age_days = EXCLUDED.max_age_days,
    check_days = EXCLUDED.check_days, save_from_months = EXCLUDED.save_from_months, updated_at = CURRENT_TIMESTAMP;

-- ******************* budget history *******************

-- name: InsertBudgetChange :one
INSERT INTO budget_change (budget_id, kind, before_lines, after_lines, reason, actor)
VALUES (sqlc.arg(budget_id)::BIGINT, sqlc.arg(kind)::VARCHAR, sqlc.arg(before_lines)::JSONB,
    sqlc.arg(after_lines)::JSONB, sqlc.arg(reason)::TEXT, sqlc.arg(actor)::TEXT)
RETURNING *;

-- name: ListBudgetChanges :many
SELECT * FROM budget_change WHERE budget_id = sqlc.arg(budget_id)::BIGINT ORDER BY id DESC;

-- ******************* plan *******************

-- name: ListGoals :many
SELECT * FROM goal WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY priority, id;

-- name: InsertGoal :one
INSERT INTO goal (user_id, name, kind, priority, spend_rule, spend_on, advance_amount, advance_on, monthly_cost,
    pays_shortfall, account_id, registered, borrow_rank, private, status, confidence, note)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
RETURNING id;

-- name: UpdateGoal :execrows
UPDATE goal SET name = $3, kind = $4, priority = $5, spend_rule = $6, spend_on = $7, advance_amount = $8,
    advance_on = $9, monthly_cost = $10, pays_shortfall = $11, account_id = $12, registered = $13,
    borrow_rank = $14, private = $15, status = $16, confidence = $17, note = $18, updated_at = CURRENT_TIMESTAMP
WHERE id = $1 AND user_id = $2;

-- name: LockGoal :one
SELECT id FROM goal WHERE id = $1 AND user_id = $2 FOR UPDATE;

-- name: DeleteGoal :execrows
DELETE FROM goal WHERE id = $1 AND user_id = $2;

-- name: ListGoalParts :many
SELECT p.* FROM goal_part p JOIN goal g ON g.id = p.goal_id
WHERE g.user_id = sqlc.arg(user_id)::BIGINT ORDER BY p.goal_id, p.position;

-- name: DeleteGoalParts :exec
DELETE FROM goal_part WHERE goal_id = sqlc.arg(goal_id)::BIGINT;

-- name: InsertGoalPart :exec
INSERT INTO goal_part (goal_id, position, name, amount, confidence, note) VALUES ($1, $2, $3, $4, $5, $6);

-- name: ListGoalEarmarks :many
SELECT e.* FROM goal_earmark e JOIN goal g ON g.id = e.goal_id
WHERE g.user_id = sqlc.arg(user_id)::BIGINT ORDER BY e.effective_on, e.id;

-- name: InsertGoalEarmark :exec
INSERT INTO goal_earmark (goal_id, amount, effective_on, note) VALUES ($1, $2, $3, $4);

-- name: ListGoalFollowCosts :many
SELECT * FROM goal_follow_cost WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY id;

-- name: UpsertGoalFollowCost :one
INSERT INTO goal_follow_cost (user_id, goal_id, name, amount, months_after, not_before, confidence, note)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (goal_id, lower(name)) DO UPDATE SET name = EXCLUDED.name, amount = EXCLUDED.amount,
    months_after = EXCLUDED.months_after, not_before = EXCLUDED.not_before,
    confidence = EXCLUDED.confidence, note = EXCLUDED.note
RETURNING id;

-- name: DeleteGoalFollowCost :execrows
DELETE FROM goal_follow_cost WHERE id = $1 AND user_id = $2;

-- name: ListGoalPrerequisites :many
SELECT p.* FROM goal_prerequisite p JOIN goal g ON g.id = p.goal_id
WHERE g.user_id = sqlc.arg(user_id)::BIGINT ORDER BY p.goal_id, p.planned_cost_id;

-- name: DeleteGoalPrerequisites :exec
DELETE FROM goal_prerequisite WHERE goal_id = sqlc.arg(goal_id)::BIGINT;

-- name: InsertGoalPrerequisite :exec
INSERT INTO goal_prerequisite (goal_id, planned_cost_id) VALUES ($1, $2);

-- name: ListVisiblePayrolls :many
-- The user's own, and those shared with one of the user's households.
SELECT sqlc.embed(p), sqlc.embed(s) FROM payroll p JOIN income_source s ON s.id = p.income_source_id
WHERE s.user_id = sqlc.arg(user_id)::BIGINT OR p.shared_household_id = ANY(sqlc.arg(household_ids)::BIGINT[])
ORDER BY s.id;

-- name: ListSalaryRates :many
SELECT * FROM salary_rate WHERE income_source_id = ANY(sqlc.arg(ids)::BIGINT[]) ORDER BY income_source_id, effective_on;

-- name: ListMatchTiers :many
SELECT * FROM match_tier WHERE income_source_id = ANY(sqlc.arg(ids)::BIGINT[]) ORDER BY income_source_id, up_to_percent;

-- name: ListPayDeductions :many
SELECT * FROM pay_deduction WHERE income_source_id = ANY(sqlc.arg(ids)::BIGINT[]) ORDER BY income_source_id, name;

-- name: ListPayrollYearToDate :many
SELECT * FROM payroll_year_to_date WHERE income_source_id = ANY(sqlc.arg(ids)::BIGINT[]) ORDER BY income_source_id, through_on;

-- name: UpsertPayroll :exec
INSERT INTO payroll (income_source_id, retirement_percent, retirement_from, tax_at_source, refund_month,
    withholding_scale, shared_household_id, confidence, note)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (income_source_id) DO UPDATE SET retirement_percent = EXCLUDED.retirement_percent,
    retirement_from = EXCLUDED.retirement_from, tax_at_source = EXCLUDED.tax_at_source,
    refund_month = EXCLUDED.refund_month, withholding_scale = EXCLUDED.withholding_scale,
    shared_household_id = EXCLUDED.shared_household_id, confidence = EXCLUDED.confidence, note = EXCLUDED.note,
    updated_at = CURRENT_TIMESTAMP;

-- name: DeleteSalaryRates :exec
DELETE FROM salary_rate WHERE income_source_id = sqlc.arg(id)::BIGINT;

-- name: InsertSalaryRate :exec
INSERT INTO salary_rate (income_source_id, effective_on, annual, confidence, note) VALUES ($1, $2, $3, $4, $5);

-- name: DeleteMatchTiers :exec
DELETE FROM match_tier WHERE income_source_id = sqlc.arg(id)::BIGINT;

-- name: InsertMatchTier :exec
INSERT INTO match_tier (income_source_id, up_to_percent, rate) VALUES ($1, $2, $3);

-- name: DeletePayDeductions :exec
DELETE FROM pay_deduction WHERE income_source_id = sqlc.arg(id)::BIGINT;

-- name: InsertPayDeduction :exec
INSERT INTO pay_deduction (income_source_id, name, per_pay, confidence, note) VALUES ($1, $2, $3, $4, $5);

-- name: DeletePayrollYearToDate :exec
DELETE FROM payroll_year_to_date WHERE income_source_id = sqlc.arg(id)::BIGINT;

-- name: InsertPayrollYearToDate :exec
INSERT INTO payroll_year_to_date (income_source_id, through_on, gross, cpp, cpp2, ei, retirement, tax_saved,
    last_year_tax_saved, confidence, note)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: ListPlanAssumptions :many
SELECT * FROM plan_assumption WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY name;

-- name: DeletePlanAssumptions :exec
DELETE FROM plan_assumption WHERE user_id = sqlc.arg(user_id)::BIGINT;

-- name: InsertPlanAssumption :exec
INSERT INTO plan_assumption (user_id, name, value, confidence, note) VALUES ($1, $2, $3, $4, $5);

-- name: ListPlanCorrectionsOff :many
SELECT name FROM plan_correction_off WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY name;

-- name: DeletePlanCorrectionsOff :exec
DELETE FROM plan_correction_off WHERE user_id = sqlc.arg(user_id)::BIGINT;

-- name: InsertPlanCorrectionOff :exec
INSERT INTO plan_correction_off (user_id, name) VALUES ($1, $2);

-- name: ListSpendingRises :many
SELECT * FROM spending_rise WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY category_id NULLS LAST;

-- name: ListSpendingRiseRates :many
SELECT r.* FROM spending_rise_rate r JOIN spending_rise s ON s.id = r.spending_rise_id
WHERE s.user_id = sqlc.arg(user_id)::BIGINT ORDER BY r.spending_rise_id, r.from_year;

-- name: DeleteSpendingRises :exec
DELETE FROM spending_rise WHERE user_id = sqlc.arg(user_id)::BIGINT;

-- name: InsertSpendingRise :one
INSERT INTO spending_rise (user_id, category_id, anniversary_month, first_year) VALUES ($1, $2, $3, $4) RETURNING id;

-- name: InsertSpendingRiseRate :exec
INSERT INTO spending_rise_rate (spending_rise_id, from_year, percent, confidence, note) VALUES ($1, $2, $3, $4, $5);

-- name: ListRegisteredRooms :many
SELECT * FROM registered_room WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY as_of DESC;

-- name: DeleteRegisteredRooms :exec
DELETE FROM registered_room WHERE user_id = sqlc.arg(user_id)::BIGINT;

-- name: InsertRegisteredRoom :exec
INSERT INTO registered_room (user_id, as_of, amount, withdrawn_this_year, confidence, note) VALUES ($1, $2, $3, $4, $5, $6);

-- name: ListRegisteredLimits :many
SELECT * FROM registered_limit WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY year;

-- name: DeleteRegisteredLimits :exec
DELETE FROM registered_limit WHERE user_id = sqlc.arg(user_id)::BIGINT;

-- name: InsertRegisteredLimit :exec
INSERT INTO registered_limit (user_id, year, amount, confidence, note) VALUES ($1, $2, $3, $4, $5);

-- name: ListYearlyRefunds :many
SELECT * FROM yearly_refund WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY id;

-- name: UpsertYearlyRefund :one
INSERT INTO yearly_refund (user_id, name, month, amount, phase_out, confidence, note)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (user_id, lower(name)) DO UPDATE SET name = EXCLUDED.name, month = EXCLUDED.month,
    amount = EXCLUDED.amount, phase_out = EXCLUDED.phase_out, confidence = EXCLUDED.confidence, note = EXCLUDED.note
RETURNING id;

-- name: DeleteYearlyRefund :exec
DELETE FROM yearly_refund WHERE id = $1 AND user_id = $2;

-- name: ListScenarios :many
SELECT * FROM scenario WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY id;

-- name: InsertScenario :one
INSERT INTO scenario (user_id, name, note, changes) VALUES ($1, $2, $3, $4) RETURNING id;

-- name: UpdateScenario :execrows
UPDATE scenario SET name = $3, note = $4, changes = $5, updated_at = CURRENT_TIMESTAMP WHERE id = $1 AND user_id = $2;

-- name: DeleteScenario :execrows
DELETE FROM scenario WHERE id = $1 AND user_id = $2;

-- name: InsertPlanSnapshot :one
INSERT INTO plan_snapshot (user_id, name, origin, rough, taken_on, inputs) VALUES ($1, $2, $3, $4, $5, $6)
-- Two requests may save the same automatic one; the first is enough.
ON CONFLICT DO NOTHING
RETURNING id;

-- name: InsertPlanSnapshotOutcome :exec
INSERT INTO plan_snapshot_outcome (plan_snapshot_id, goal_id, name, private, target, funded_month, spent_month, shortfall)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListPlanSnapshotOutcomes :many
SELECT * FROM plan_snapshot_outcome WHERE plan_snapshot_id = sqlc.arg(id)::BIGINT ORDER BY goal_id;

-- name: HasPlanSnapshot :one
SELECT EXISTS (
    SELECT 1 FROM plan_snapshot WHERE user_id = $1 AND origin = $2 AND taken_on >= sqlc.arg(since)::DATE
);

-- name: ListPlanUsers :many
-- Everyone with a goal still to reach, and their households.
SELECT u.id, ARRAY(SELECT hu.household_id FROM household_user hu WHERE hu.user_id = u.id ORDER BY hu.household_id)::BIGINT[] AS household_ids
FROM users u
WHERE EXISTS (SELECT 1 FROM goal g WHERE g.user_id = u.id AND g.status <> 'done')
ORDER BY u.id;

-- name: InsertPlanSnapshotMonth :exec
INSERT INTO plan_snapshot_month (plan_snapshot_id, month, take_home, spending, chequing, saved, savings_target)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: InsertPlanSnapshotGoal :exec
INSERT INTO plan_snapshot_goal (plan_snapshot_id, month, goal_id, balance) VALUES ($1, $2, $3, $4);

-- name: ListPlanSnapshots :many
SELECT * FROM plan_snapshot WHERE user_id = sqlc.arg(user_id)::BIGINT ORDER BY taken_on DESC, id DESC;

-- name: ListPlanSnapshotMonths :many
SELECT * FROM plan_snapshot_month WHERE plan_snapshot_id = sqlc.arg(id)::BIGINT ORDER BY month;

-- name: ListPlanSnapshotGoals :many
SELECT * FROM plan_snapshot_goal WHERE plan_snapshot_id = sqlc.arg(id)::BIGINT ORDER BY month, goal_id;

-- name: ListTaxYears :many
SELECT * FROM tax_year ORDER BY year;

-- name: ListTaxBrackets :many
SELECT * FROM tax_bracket ORDER BY year, schedule, threshold;

-- name: ListTaxHealthPremiums :many
SELECT * FROM tax_health_premium ORDER BY year, over_income;

-- name: ListPlanTransactions :many
SELECT * FROM transaction
WHERE deleted_at IS NULL
  AND ((household_id IS NULL AND author_id = sqlc.arg(user_id)::BIGINT) OR household_id = ANY(sqlc.arg(household_ids)::BIGINT[]))
  AND transaction_date >= sqlc.arg(since)::TIMESTAMPTZ AND transaction_date < sqlc.arg(before)::TIMESTAMPTZ;
