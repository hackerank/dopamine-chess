-- 0001: people (and, later, bots) and their log-in sessions.
-- The application normalises input first; these constraints are the last line
-- of defence, so bad data cannot get in even through a bug.

CREATE TABLE users (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    handle        text        NOT NULL,
    email         text,
    phone         text,
    password_hash text,
    is_bot        boolean     NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL DEFAULT now(),

    -- 3 to 20 characters: a letter, then letters, digits or underscores.
    CONSTRAINT users_handle_format CHECK (handle ~ '^[A-Za-z][A-Za-z0-9_]{2,19}$'),
    -- E.164: a plus, a non-zero digit, 8 to 15 digits in all.
    CONSTRAINT users_phone_format CHECK (phone ~ '^\+[1-9][0-9]{7,14}$'),
    -- A person signs in with an email or a phone, and a password. Bots do neither.
    CONSTRAINT users_human_can_sign_in CHECK (
        is_bot OR ((email IS NOT NULL OR phone IS NOT NULL) AND password_hash IS NOT NULL)
    ),
    -- Unique constraints ignore NULLs, so "unique when present" needs nothing more.
    CONSTRAINT users_email_unique UNIQUE (email),
    CONSTRAINT users_phone_unique UNIQUE (phone)
);

-- "Magnus" and "magnus" are the same handle.
CREATE UNIQUE INDEX users_handle_lower_unique ON users (lower(handle));

CREATE TABLE sessions (
    -- SHA-256 of the cookie's token: a leaked table cannot be replayed as cookies.
    token_hash bytea       PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);

-- Finding a user's sessions ("log out my other sessions", the cascade on delete).
CREATE INDEX sessions_user_id ON sessions (user_id);
