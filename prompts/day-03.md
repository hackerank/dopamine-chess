You're pairing with me on Day 3 of a 7-day build of Dopamine Chess, a lightweight chess.com-style web app. I'm teaching this build as I go, so prefer conventional, explainable choices over clever ones, and give a one-line reason for each decision.

WHERE WE ARE
Days 1 and 2 are done and tagged ep1-end and ep2-end. One Go service on Railway serves the built React app and the API from one origin, with Railway Postgres behind it. The rules of chess live in server/internal/rules, POST /api/position replays a move list and returns the position, and the browser has a playable pass-and-play board. There are no database tables yet. Read CLAUDE.md and skim the repo before you ask anything.

HOW WE WORK
1. Clarify first. Before you create or change any file, ask every question you need answered in one batch (8 at most). Don't guess names, versions or paths.
2. Then propose a plan for the phases below and wait for my approval.
3. One phase at a time. At the end of each phase: run that phase's checks and show me the output, summarise the change in 3 to 5 bullets, commit with a clear message, then STOP until I type "continue".
4. Dependencies: standard library first. Today you may add exactly two: the Go module golang.org/x/crypto (for argon2id) and the npm package react-router. Ask before adding anything else.
5. Secrets: configuration comes only from environment variables. Never print, log or commit secrets; .env stays git-ignored.
6. Ask before every git push. If the same thing fails twice, stop and explain the root cause instead of trying a third variation.
7. No assistant attribution anywhere: no "Generated with" footers, no Co-Authored-By trailers, and no notes crediting an AI tool in commits, code, comments or docs.
8. Tests first. For each rule, write the failing test, show me it failing once, then write the code that makes it pass.
9. Security choices out loud. Whenever you make one (hashing, cookies, error messages, limits, SQL), name it in your phase summary with a one-line reason. Use parameterised queries only; never build SQL from strings.

THE IDEA FOR TODAY
Authentication answers "who are you?"; authorization answers "what may you do?". Today we build both. People identify with an email address or a mobile number plus a password. There's no second factor and no SMS or email verification yet, so we check formats, not ownership, and we say so.

DAY 3 SCOPE

Phase 1: Database foundations
- A small migration runner in server/internal/db: numbered .sql files compiled into the binary, applied in order at startup, each in its own transaction, recorded in a schema_migrations table, under a Postgres advisory lock. A failed migration stops the server with a clear error, so a bad deploy never goes live.
- From today DATABASE_URL is required: without it the server exits at startup with a clear message.
- Migration 0001 creates:
  - users: id (uuid, gen_random_uuid()), handle, email, phone, password_hash, is_bot (default false), created_at. Handles are unique regardless of letter case (a unique index on lower(handle)); email and phone are each unique when present. Checks: a handle matches ^[A-Za-z][A-Za-z0-9_]{2,19}$; a phone matches ^\+[1-9][0-9]{7,14}$; a human (is_bot false) has an email or a phone, and a password hash.
  - sessions: token_hash (bytea primary key), user_id (references users, cascade on delete), created_at, expires_at.
Checks: start the server twice and show the second start applies nothing; show \d users and \d sessions from psql.

Phase 2: The building blocks (pure functions, tests first)
- Identifiers: the client sends what the person typed plus a country code. Anything containing @ is an email: trimmed, lower-cased, and it must parse with net/mail as a bare address. Anything else is a phone: strip spaces, dashes, dots and brackets, drop one leading 0, join it to the country code (default +91), and require E.164. A number typed with its own leading + ignores the country code.
- Handles: 3 to 20 characters, letters, digits and underscores, starting with a letter; a short reserved list (admin, support, system) in any letter case. The default handle is an adjective plus a chess piece plus three digits, for example BoldBishop482, picked with crypto/rand and kept within 20 characters.
- Passwords: 8 to 128 characters, no composition rules. Hash with argon2id at OWASP's minimum (m=19456 KiB, t=2, p=1), a random 16-byte salt and a 32-byte key, stored as a PHC string ($argon2id$v=19$m=...,t=...,p=...$salt$hash). Verify with a constant-time comparison.
- Session tokens: 32 bytes from crypto/rand, base64url in the cookie; the database stores only their SHA-256.
Checks: go test ./... with table-driven cases for every rule above, including 98123 45678, 098123 45678 and +91 98123 45678 all normalising to +919812345678.

Phase 3: The auth API
- POST /api/auth/signup {identifier, countryCode, password}: create the user with a generated handle and log them in. When the generated handle collides, retry with a new one; let the unique index decide rather than checking first. An email or phone already in use gets 409 with a plain message (a known trade-off: sign-up reveals that an account exists, and rate limiting keeps that slow).
- POST /api/auth/login {identifier, countryCode, password}: one generic 401 for every failure, "Wrong email, mobile number or password." When no user matches, still run a dummy argon2id verify so response times don't reveal which accounts exist. Bot accounts can never log in.
- POST /api/auth/logout deletes the session row and clears the cookie.
- GET /api/me returns {id, handle, email, phone, createdAt}. PATCH /api/me {handle} renames: 400 for a bad format, 409 if taken in any letter case. POST /api/me/password {currentPassword, newPassword} changes the password and ends every other session.
- Session cookie: HttpOnly, SameSite=Lax, Path=/, 30-day expiry, and Secure in production; COOKIE_SECURE=false turns Secure off only for local http. Middleware loads the session and its user; an expired session counts as none; requireAuth answers 401 JSON.
- Authorization by design: every route that changes an account works on /api/me, so there's no user id in a URL to tamper with.
- Cross-site safety: state-changing requests must be JSON and carry an Origin header listed in APP_ORIGIN (comma-separated, so local dev can allow the Vite port too); otherwise 403.
- Rate limits, in memory: at most 10 failed log-ins per normalised identifier and 50 per client IP every 15 minutes, and 10 sign-ups per IP per hour, answered with 429 and Retry-After. On Railway the client IP is the X-Real-IP header its edge sets; locally, the socket address.
- Integration tests against a real Postgres (a separate test database, never the dev one) for every endpoint above, and CI gains a Postgres service so they run on every push.
Checks: go test ./... (unit and integration), then a curl session with a cookie jar: sign up, GET /api/me, log out, GET /api/me returns 401.

Phase 4: The UI
- React Router routes: /signup, /login, /settings and / (the game). Signed-out visitors to / or /settings go to /login?next=..., and after logging in they return there; next must be a path on this site, never a full URL.
- One "Email or mobile number" field: when the input looks like a phone number, show a country-code picker defaulting to +91. Password field with show/hide.
- After sign-up, welcome the player by their generated handle and point them to Settings to change it.
- Settings: change handle, change password, log out. A header on every page shows the handle and a log-out button.
- Show the server's error messages as they are; never invent a different reason.
Checks: the type check and npm run build pass, then give me a short manual test script for the DONE WHEN list.

Phase 5: Security review
- Review the whole diff since ep2-end as a sceptical security reviewer: SQL injection, password storage, session handling, cookie flags, cross-site requests, account enumeration, rate limiting, open redirects, secrets in logs. List findings by severity with file and line; fix only what I approve.
- Then help me break it on camera: a SQL injection attempt in the login form, registering magnus when Magnus exists, 11 wrong passwords in a row, a cross-site POST without our Origin, and the users and sessions tables showing no plain passwords or raw tokens.

Phase 6: Ship
- Push after I approve; CI is green with Postgres; Railway deploys and runs the migration. Sign up on the live URL and confirm the cookie is Secure there.
- Add today's lesson to CLAUDE.md in one line.
- Tag ep3-end and push the tag after I approve.

DONE WHEN
- I can sign up with an email, log out and log back in, on localhost and on the live URL.
- I can sign up with a mobile number; 98123 45678, 098123 45678 and +91 98123 45678 all reach the same account.
- New accounts get a handle like BoldBishop482; renaming to a taken handle in any letter case is refused.
- A refresh keeps me logged in; log-out ends the session on the server too.
- The database holds no plain passwords and no raw session tokens.
- A wrong email and a wrong password produce the same error.
- Requests without a session get 401, and no endpoint accepts another user's id.
- Changing my password logs out my other sessions.
- The 11th wrong password in a row for one account gets 429.
- go test ./... passes locally and in CI, and the migration ran on Railway.

OUT OF SCOPE TODAY
Email or SMS verification, password reset, social login, two-factor, profile pictures, deleting accounts, handle-change cooldowns, admin roles, bots, friends, online status, saving games.

Start by reading CLAUDE.md, then ask your questions.
