-- migrate:up
SET search_path TO transactions, public;

DROP TABLE IF EXISTS llm_message;
DROP TABLE IF EXISTS llm_session;

DROP INDEX IF EXISTS idx_household_guild_id;
ALTER TABLE household DROP CONSTRAINT IF EXISTS household_guild_id_key;
ALTER TABLE household DROP COLUMN IF EXISTS guild_id;

DROP INDEX IF EXISTS idx_users_discord_id;
DROP INDEX IF EXISTS idx_users_discord_id_unique_not_null;
DROP INDEX IF EXISTS idx_users_telegram_id_unique_not_null;
DROP INDEX IF EXISTS idx_users_phone_number_unique_not_null;
DROP INDEX IF EXISTS idx_users_whatsapp_id_unique_not_null;
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_discord_id_key;
ALTER TABLE users
    DROP COLUMN IF EXISTS discord_id,
    DROP COLUMN IF EXISTS telegram_id,
    DROP COLUMN IF EXISTS phone_number,
    DROP COLUMN IF EXISTS whatsapp_id;

COMMENT ON TABLE household IS 'Groups users together into a shared financial unit.';
COMMENT ON TABLE users IS 'Stores identity information for individuals.';
COMMENT ON COLUMN users.name IS 'The display name of the user.';

-- migrate:down
SET search_path TO transactions, public;

ALTER TABLE users
    ADD COLUMN discord_id VARCHAR,
    ADD COLUMN telegram_id VARCHAR,
    ADD COLUMN phone_number VARCHAR,
    ADD COLUMN whatsapp_id VARCHAR;
ALTER TABLE users ADD CONSTRAINT users_discord_id_key UNIQUE (discord_id);
CREATE INDEX idx_users_discord_id ON users(discord_id);
CREATE UNIQUE INDEX idx_users_discord_id_unique_not_null ON users(discord_id) WHERE discord_id IS NOT NULL;
CREATE UNIQUE INDEX idx_users_telegram_id_unique_not_null ON users(telegram_id) WHERE telegram_id IS NOT NULL;
CREATE UNIQUE INDEX idx_users_phone_number_unique_not_null ON users(phone_number) WHERE phone_number IS NOT NULL;
CREATE UNIQUE INDEX idx_users_whatsapp_id_unique_not_null ON users(whatsapp_id) WHERE whatsapp_id IS NOT NULL;

ALTER TABLE household ADD COLUMN guild_id VARCHAR;
UPDATE household SET guild_id = 'legacy-' || id WHERE guild_id IS NULL;
ALTER TABLE household ALTER COLUMN guild_id SET NOT NULL;
ALTER TABLE household ADD CONSTRAINT household_guild_id_key UNIQUE (guild_id);
CREATE INDEX idx_household_guild_id ON household(guild_id);

CREATE TABLE llm_session (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL,
    source_id VARCHAR NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id) REFERENCES users(id)
);
CREATE INDEX idx_llm_session_source_id ON llm_session(source_id);
CREATE INDEX idx_llm_session_user_id ON llm_session(user_id);

CREATE TABLE llm_message (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    session_id BIGINT NOT NULL,
    parent_id BIGINT,
    role VARCHAR NOT NULL,
    contents JSONB NOT NULL,
    user_id BIGINT NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (session_id) REFERENCES llm_session(id),
    FOREIGN KEY (user_id) REFERENCES users(id),
    FOREIGN KEY (parent_id) REFERENCES llm_message(id)
);
CREATE INDEX idx_llm_message_session_id ON llm_message(session_id);
CREATE INDEX idx_llm_message_created_at ON llm_message(created_at);

COMMENT ON TABLE household IS 'Groups users together into a shared financial unit, linked to a Discord server.';
COMMENT ON COLUMN household.guild_id IS 'The Discord Guild (server) ID associated with this household.';
COMMENT ON TABLE users IS 'Stores identity information for individuals linked to Discord accounts.';
COMMENT ON COLUMN users.discord_id IS 'The unique ID provided by the Discord API.';
COMMENT ON COLUMN users.name IS 'The display name or username of the Discord user.';
