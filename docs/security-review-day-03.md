# Security review: Day 3 (accounts and sessions)

Scope: everything from `ep2-end` to the end of Day 3, read as a sceptical reviewer looking at
SQL injection, password storage, session handling, cookie flags, cross-site requests, account
enumeration, rate limiting, open redirects and secrets in logs.

Each fix was written test-first and has its own commit, so it can be reviewed on its own.

## Findings

| # | Severity | Finding | Status |
|---|---|---|---|
| M1 | Medium | Rate limits checked before counting: simultaneous guesses slipped past | Fixed, `5e615f9` |
| M2 | Medium | No cap on simultaneous argon2id work: memory exhaustion | Fixed, `602a08f` |
| M3 | Medium | `X-Real-IP` trusted on Railway; their docs don't say the edge overwrites a client's value | Live check below |
| L1 | Low | No security headers: clickjacking, MIME sniffing, no CSP or HSTS | Fixed, `1c83298` |
| L2 | Low | Password change kept the current session token | Fixed, `09d5cf9` |
| L3 | Low | Session rows lingered (re-login from one browser; expired rows of absent users) | Fixed, `0380f9d` |
| L4 | Low | Anyone can lock an account for 15 minutes with 10 wrong guesses | Accepted: the cost of a per-account limit |
| I1 | Info | Sign-up's 409 reveals that an account exists | Accepted in the brief; slowed by the sign-up limit |
| I2 | Info | Cookie could not be protected from sibling subdomains | Fixed, `cd8c529` (`__Host-` prefix over https) |
| I3 | Info | An unreachable server looked like "logged out" | Fixed, `6ef676a` |
| I4 | Info | CI database password visible; startup log lists origins | Accepted: throwaway CI database, no secrets logged |

### M1: limits were checked, then counted later

The log-in handler asked "is this identifier over the limit?" first and recorded the failure only
after argon2id had run (about 30 ms later). Requests arriving together all passed the check before
any was counted.

- **Evidence before:** 40 simultaneous wrong passwords for one account gave **17 × 401** (guesses
  checked) and 23 × 429, against a limit of 10.
- **Fix:** `ratelimit.Take` checks and records in one locked step; a refused attempt is not
  recorded; `Undo` gives one back. Log-in takes its IP and identifier slots before verifying and
  returns them on success, because the limits count failures.
- **Evidence after:** the same burst gives exactly **10 × 401 and 30 × 429**
  (`TestSimultaneousGuessesStillStopAtTen`, `TestTakeIsAtomicUnderABurst`).

### M2: argon2id had no concurrency cap

Each hash or verify allocates about 19 MiB. Nothing limited how many ran at once.

- **Evidence before:** 40 parallel log-ins took the server from 36 MiB to **271 MiB**.
- **Fix:** `internal/workgate`, a counting semaphore of 4 slots around every hash and verify. A
  request that waits more than 5 s gets 503 with `Retry-After` (`TestBusyServerAnswers503`).
- **Evidence after:** 200 simultaneous log-ins, each from its own IP so every one runs argon2id,
  all completed in 2.1 s and memory peaked at **216 MiB**. Memory now grows with the number of
  slots, not with the number of requests. The rest above 4 × 19 MiB is garbage the Go runtime
  has not collected yet; on a small instance, set `GOMEMLIMIT` (for example `350MiB`) to make it
  collect sooner.

### M3: is `X-Real-IP` really set by Railway's edge? (live check)

The server trusts `X-Real-IP` only when `RAILWAY_ENVIRONMENT_ID` is set. Railway documents the
header as the client's IP, but not whether a value sent by the client is replaced. If it is not
replaced, per-IP limits can be dodged; the per-account limit still holds.

**Check on the live URL** (replace `$LIVE`): 51 wrong log-ins, each for a different account and
each with a different made-up `X-Real-IP`.

```sh
LIVE=https://your-app.up.railway.app
for i in $(seq 1 51); do
  curl -s -o /dev/null -w "$i %{http_code}\n" "$LIVE/api/auth/login" \
    -H "Origin: $LIVE" -H 'Content-Type: application/json' \
    -H "X-Real-IP: 10.66.$((i / 250)).$((i % 250))" \
    -d "{\"identifier\":\"probe$i@example.com\",\"password\":\"wrong guess\"}"
done | tail -2
```

- **51st is 429:** the edge replaced the made-up header with your real IP. Nothing to do.
- **51st is 401:** the edge passed the made-up value through. Tell me, and the per-IP key moves to
  a value the client cannot choose.

### L1: no security headers

Another site could load our Settings page in a hidden frame and trick clicks on it.

- **Fix:** every response now carries `Content-Security-Policy: default-src 'self'; base-uri 'self';
  form-action 'self'; frame-ancestors 'none'; object-src 'none'`, `X-Frame-Options: DENY`,
  `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, and over https
  `Strict-Transport-Security: max-age=31536000` (`TestSecurityHeaders`).
- **Checked** in headless Chrome: the built app renders with no CSP violations.

### L2: password change kept the current token

Other sessions ended, but this browser's token survived, so a copy of it stolen before the change
still worked. Now the change deletes every session of the user and creates one fresh session in
the same transaction; the response carries the new cookie (`TestChangePasswordEndsOtherSessions`,
`TestChangePasswordReplacesAllSessions`).

### L3: session rows lingered

Logging in again from the same browser left the old row behind, and expired rows were deleted only
when their owner logged in again. Now log-in and sign-up delete the browser's previous session, and
a janitor deletes every expired session at startup and hourly
(`TestLoginAgainReplacesThisBrowsersSession`, `TestDeleteExpiredSessionsForEveryone`).

### I2 and I3

- Over https the cookie is `__Host-dc_session`: browsers accept it only when Secure, `Path=/` and
  without a Domain, so a sibling subdomain cannot plant or override it.
- If `GET /api/me` gets no usable answer, protected pages show the error and a Retry button rather
  than sending the visitor to log in for the wrong reason.

## What passed review

- **SQL:** every query is a constant string with `$n` parameters (`internal/store`). Lookups by
  email or phone are two fixed queries, never a column name pasted in.
- **Passwords:** argon2id at OWASP's minimum, a random salt per hash, parameters read back within
  limits, constant-time comparison.
- **Session tokens:** 32 random bytes; the database keeps only their SHA-256.
- **Cookie:** HttpOnly, SameSite=Lax, Path=/, no Domain, Secure in production, 30-day Max-Age.
- **Cross-site requests:** state changes must be JSON from an `APP_ORIGIN` origin; `Origin: null`
  is refused.
- **Enumeration at log-in:** one message for every failure, a dummy verify for unknown accounts,
  and unknown identifiers count toward limits too, so a 429 says nothing about existence.
- **Open redirects:** `next` must be a same-site path (`web/src/next.ts`).
- **Logs:** no identifiers, passwords or tokens; request lines record method, path, status and
  duration only.
- **Authorization:** every account change goes through `/api/me`, acting on the session's own
  user; unknown JSON fields such as `"id"` are rejected.

## Breaking it on camera

Setup: `make db-up && make build && make run`, then open http://localhost:8080 and sign up once
(the examples below assume `magnus@example.com` with password `correct horse`).

### 1. SQL injection in the log-in form

In the log-in form, try each of these as the email, with any password:

- `' OR '1'='1' --`
- `admin'--@example.com` (a valid email address that contains SQL)

Both get **"Wrong email, mobile number or password."** The second one even reaches the database,
as a value: the query is fixed text with a `$1` placeholder, and the value travels separately, so
it can only ever be compared with the `email` column. The same with curl:

```sh
curl -s localhost:8080/api/auth/login -H 'Origin: http://localhost:8080' \
  -H 'Content-Type: application/json' \
  -d "{\"identifier\":\"admin'--@example.com\",\"password\":\"' OR '1'='1\"}"
```

### 2. Registering `magnus` when `Magnus` exists

1. As the first account, open Settings and rename to `Magnus`.
2. Sign up a second account (a private window), open Settings, try `magnus`, then `MAGNUS`.

Both get **"That handle is taken."** The database decides, through the unique index on
`lower(handle)`; the server never checks first, so two people cannot race for the same name.

### 3. Eleven wrong passwords in a row

In the log-in form, type the wrong password ten times: each says "Wrong email, mobile number or
password." The eleventh says **"Too many attempts. Try again in 15 minutes."** With curl, showing
the `Retry-After` header:

```sh
for i in $(seq 1 11); do
  curl -s -o /dev/null -D - localhost:8080/api/auth/login -H 'Origin: http://localhost:8080' \
    -H 'Content-Type: application/json' \
    -d '{"identifier":"magnus@example.com","password":"wrong guess"}' \
    | grep -E '^HTTP|^Retry-After' | tr -d '\r' | tr '\n' ' '; echo
done
```

The counts live in memory, so restarting the server resets them (useful between takes).

### 4. A cross-site POST without our Origin

With curl, pretending to be another site:

```sh
curl -s -w '  [%{http_code}]\n' localhost:8080/api/auth/logout \
  -H 'Origin: https://evil.example' -H 'Content-Type: application/json' -d '{}'
curl -s -w '  [%{http_code}]\n' localhost:8080/api/auth/logout \
  -H 'Origin: http://localhost:8080' -H 'Content-Type: application/x-www-form-urlencoded' -d 'a=1'
```

The first gets **403 "Cross-site request refused."**, the second **403 "Requests must be sent as
JSON."** In a real browser, while logged in:

```sh
python3 -m http.server 9000 -d docs/demo
open http://localhost:9000/cross-site.html
```

The hidden form gets 403, the JSON fetch is blocked by the browser before it is sent, and the
framed Settings page refuses to display. Afterwards you are still logged in and your handle is
unchanged.

### 5. No plain passwords or raw tokens in the database

```sh
make psql
```

```sql
SELECT handle, email, phone, password_hash FROM users;
SELECT encode(token_hash, 'hex') AS token_hash, user_id, expires_at FROM sessions;
```

Every `password_hash` starts with `$argon2id$v=19$m=19456,t=2,p=1$`, and sessions hold 64-character
hex digests. Then copy the `dc_session` cookie value from the browser (DevTools → Application →
Cookies), and show that the database has its SHA-256, never the value itself:

```sql
-- paste the cookie value in place of COOKIE (base64url, 43 characters)
SELECT count(*) AS stored_as_plain FROM sessions WHERE encode(token_hash, 'escape') = 'COOKIE';
SELECT count(*) AS stored_as_sha256 FROM sessions
 WHERE token_hash = sha256(decode(translate('COOKIE', '-_', '+/') || '=', 'base64'));
```

The first query returns 0 and the second returns 1.
