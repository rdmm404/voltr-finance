-- migrate:up
SET search_path TO transactions, public;

ALTER TABLE transaction
    ALTER COLUMN amount TYPE NUMERIC(12,2) USING round(amount::numeric, 2);

DROP INDEX IF EXISTS idx_transaction_transaction_id;
ALTER TABLE transaction DROP CONSTRAINT IF EXISTS transaction_transaction_id_key;
ALTER TABLE transaction DROP COLUMN IF EXISTS transaction_id;

-- migrate:down
SET search_path TO transactions, public;

ALTER TABLE transaction
    ALTER COLUMN amount TYPE REAL USING amount::real;

ALTER TABLE transaction ADD COLUMN transaction_id VARCHAR;
UPDATE transaction SET transaction_id = 'legacy-' || id WHERE transaction_id IS NULL;
ALTER TABLE transaction ALTER COLUMN transaction_id SET NOT NULL;
ALTER TABLE transaction ADD CONSTRAINT transaction_transaction_id_key UNIQUE (transaction_id);
CREATE INDEX idx_transaction_transaction_id ON transaction(transaction_id);
COMMENT ON COLUMN transaction.transaction_id IS 'A unique hash or external identifier to prevent duplicate entries.';
