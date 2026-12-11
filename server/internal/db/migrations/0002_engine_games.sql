-- 0002: engine opponents and the games played against them.
-- A game's moves are its source of truth: the position always comes from
-- replaying them through internal/rules, so no board state is stored.

-- Lets bots reference (id, is_bot) and so accept only bot accounts.
ALTER TABLE users ADD CONSTRAINT users_id_is_bot_unique UNIQUE (id, is_bot);

-- One bot account per engine. The engine id matches internal/engine's catalog.
CREATE TABLE bots (
    user_id     uuid    PRIMARY KEY,
    is_bot      boolean NOT NULL DEFAULT true CHECK (is_bot),
    engine      text    NOT NULL CHECK (engine ~ '^[a-z][a-z0-9-]{1,31}$'),
    description text    NOT NULL CHECK (description <> ''),
    position    int     NOT NULL, -- order on the Play page

    CONSTRAINT bots_engine_unique UNIQUE (engine),
    -- (user_id, true) must be a row in users: a person can never be a bot.
    CONSTRAINT bots_user_is_a_bot FOREIGN KEY (user_id, is_bot)
        REFERENCES users (id, is_bot) ON DELETE CASCADE
);

-- Bot accounts have no email, phone or password, so they can never log in.
WITH new_bots AS (
    INSERT INTO users (handle, is_bot) VALUES
        ('StockfishBot', true),
        ('MaiaBot', true),
        ('ArasanBot', true),
        ('GnuChessBot', true),
        ('LeelaBot', true)
    RETURNING id, handle
)
INSERT INTO bots (user_id, engine, description, position)
SELECT id, d.engine, d.description, d.position
FROM new_bots
JOIN (VALUES
    ('StockfishBot', 'stockfish', 'The strongest engine there is, holding itself back to a target Elo.', 1),
    ('MaiaBot', 'maia', 'A neural net trained on human games: it plays like a person of that rating.', 2),
    ('ArasanBot', 'arasan', 'A veteran engine with a classic style, aiming at a target Elo.', 3),
    ('GnuChessBot', 'gnuchess', 'The GNU Project''s engine since 1984; easier levels search less deeply.', 4),
    ('LeelaBot', 'leela', 'Leela Chess Zero''s small neural net; easier levels look at fewer positions.', 5)
) AS d (handle, engine, description, position) ON d.handle = new_bots.handle;

CREATE TABLE games (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    white_id   uuid        NOT NULL REFERENCES users (id),
    black_id   uuid        NOT NULL REFERENCES users (id),
    level      text        NOT NULL CHECK (level <> ''), -- the engine level, such as '1320' or 'easy'
    status     text        NOT NULL DEFAULT 'playing',
    result     text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT games_two_players CHECK (white_id <> black_id),
    CONSTRAINT games_status CHECK (status IN
        ('playing', 'checkmate', 'stalemate', 'threefold', 'fifty-move', 'insufficient-material', 'resigned')),
    CONSTRAINT games_result CHECK (result IN ('1-0', '0-1', '1/2-1/2')),
    -- A game in progress has no result; a finished one has the right kind.
    -- The IS NOT NULL tests matter: "NULL IN (...)" is NULL, and a CHECK that
    -- comes out NULL passes, which would let a finished game have no result.
    CONSTRAINT games_result_matches_status CHECK (
        (status = 'playing' AND result IS NULL)
        OR (status IN ('checkmate', 'resigned') AND result IS NOT NULL AND result IN ('1-0', '0-1'))
        OR (status IN ('stalemate', 'threefold', 'fifty-move', 'insufficient-material')
            AND result IS NOT NULL AND result = '1/2-1/2')
    )
);

-- "Games this player started in the last 24 hours" (the daily cap) and their games.
CREATE INDEX games_white_created ON games (white_id, created_at);
CREATE INDEX games_black_created ON games (black_id, created_at);

CREATE TABLE moves (
    game_id    uuid        NOT NULL REFERENCES games (id) ON DELETE CASCADE,
    ply        int         NOT NULL CHECK (ply >= 0), -- 0 is white's first move
    uci        text        NOT NULL CHECK (uci ~ '^[a-h][1-8][a-h][1-8][qrbn]?$'),
    san        text        NOT NULL,
    played_by  text        NOT NULL CHECK (played_by IN ('human', 'bot', 'fallback')),
    latency_ms int         CHECK (latency_ms >= 0), -- bot moves: how long the engine took
    created_at timestamptz NOT NULL DEFAULT now(),

    -- The same ply can never be written twice: the last word on every race.
    PRIMARY KEY (game_id, ply)
);
