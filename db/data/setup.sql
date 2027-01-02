SET search_path TO transactions, public;

WITH voltr_household_id AS (
    INSERT INTO household (name) VALUES ('Voltr') RETURNING id
),
groster_household_id AS (
    INSERT INTO household (name) VALUES ('Groster') RETURNING id
),
inserted_users AS (
    INSERT INTO users
    (name)
    VALUES
    ('Robert'),
    ('Val')
    RETURNING id
),
inserted_users_testers AS (
    INSERT INTO users
    (name)
    VALUES
    -- testers (solo los reales)!!!!
    ('SlowJeans92'),
    ('Levonor'),
    ('Lucas'),
    ('Rami'),
    ('Keitx')
    RETURNING id
)
INSERT INTO household_user (user_id, household_id)
SELECT iu.id, vh.id FROM inserted_users iu, voltr_household_id vh
UNION ALL
SELECT iu.id, gh.id FROM inserted_users iu, groster_household_id gh
UNION ALL
SELECT iut.id, gh.id FROM inserted_users_testers iut, groster_household_id gh;