package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hackerank/dopamine-chess/server/internal/auth"
	"github.com/hackerank/dopamine-chess/server/internal/db"
	"github.com/hackerank/dopamine-chess/server/internal/store"
	"github.com/hackerank/dopamine-chess/server/internal/testdb"
	"github.com/hackerank/dopamine-chess/server/internal/workgate"
)

const (
	genericLoginError = "Wrong email, mobile number or password."
	goodPassword      = "correct horse battery"
)

var generatedHandle = regexp.MustCompile(`^[A-Z][a-z]+(King|Queen|Rook|Bishop|Knight|Pawn)[0-9]{3}$`)

// authServer is a real HTTP server on a fresh, migrated test schema.
type authServer struct {
	url  string
	pool *pgxpool.Pool
	logs *bytes.Buffer
}

type serverOption func(*Deps)

func newAuthServer(t *testing.T, opts ...serverOption) *authServer {
	t.Helper()
	pool := testdb.New(t)
	if _, err := db.Migrate(context.Background(), pool, db.Migrations(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	deps := Deps{
		Logger:         slog.New(slog.NewJSONHandler(logs, nil)),
		DB:             pool,
		Commit:         "test",
		Web:            webStub,
		Store:          store.New(pool),
		AllowedOrigins: []string{testOrigin},
		CookieSecure:   false, // the test server speaks plain http
		TrustRealIP:    true,  // lets tests act as different clients via X-Real-IP
		Limits:         DefaultLimits(),
	}
	for _, opt := range opts {
		opt(&deps)
	}
	srv := httptest.NewServer(NewHandler(deps))
	t.Cleanup(srv.Close)
	return &authServer{url: srv.URL, pool: pool, logs: logs}
}

// browser is one client with its own cookie jar and (simulated) IP address.
type browser struct {
	t    *testing.T
	s    *authServer
	http *http.Client
	ip   string
}

func (s *authServer) browser(t *testing.T, ip string) *browser {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &browser{t: t, s: s, http: &http.Client{Jar: jar}, ip: ip}
}

type reply struct {
	status int
	header http.Header
	body   map[string]any
	raw    string
}

func (b *browser) do(method, path string, body any) reply {
	b.t.Helper()
	var r io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			b.t.Fatal(err)
		}
		r = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, b.s.url+path, r)
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Origin", testOrigin)
	req.Header.Set("Content-Type", "application/json")
	if b.ip != "" {
		req.Header.Set("X-Real-IP", b.ip)
	}
	res, err := b.http.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	out := reply{status: res.StatusCode, header: res.Header, raw: string(data)}
	if len(data) > 0 {
		_ = json.Unmarshal(data, &out.body)
	}
	return out
}

func (b *browser) signup(identifier, country, password string) reply {
	return b.do("POST", "/api/auth/signup", map[string]string{"identifier": identifier, "countryCode": country, "password": password})
}

func (b *browser) login(identifier, country, password string) reply {
	return b.do("POST", "/api/auth/login", map[string]string{"identifier": identifier, "countryCode": country, "password": password})
}

func (b *browser) me() reply { return b.do("GET", "/api/me", nil) }

func expect(t *testing.T, r reply, status int) {
	t.Helper()
	if r.status != status {
		t.Fatalf("status = %d, want %d (body %s)", r.status, status, r.raw)
	}
}

func expectError(t *testing.T, r reply, status int, message string) {
	t.Helper()
	expect(t, r, status)
	if got, _ := r.body["error"].(string); got != message {
		t.Errorf("error = %q, want %q", got, message)
	}
}

// ---- Sign-up ----

func TestSignupWithEmailLogsYouIn(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	b := s.browser(t, "203.0.113.1")

	r := b.signup("  Magnus@Example.com ", "", goodPassword)
	expect(t, r, http.StatusCreated)
	handle, _ := r.body["handle"].(string)
	if !generatedHandle.MatchString(handle) {
		t.Errorf("handle %q is not like BoldBishop482", handle)
	}
	if r.body["email"] != "magnus@example.com" || r.body["phone"] != nil || r.body["id"] == nil || r.body["createdAt"] == nil {
		t.Errorf("unexpected sign-up body: %s", r.raw)
	}

	me := b.me()
	expect(t, me, http.StatusOK)
	if me.body["id"] != r.body["id"] || me.body["handle"] != handle {
		t.Errorf("GET /api/me = %s, want the new account", me.raw)
	}
	for _, key := range []string{"id", "handle", "email", "phone", "createdAt"} {
		if _, ok := me.body[key]; !ok {
			t.Errorf("GET /api/me lacks %q", key)
		}
	}
	if strings.Contains(me.raw, "password") || strings.Contains(me.raw, "argon2") {
		t.Errorf("GET /api/me leaks password data: %s", me.raw)
	}
}

func TestSessionCookieFlags(t *testing.T) {
	t.Parallel()
	for _, secure := range []bool{false, true} {
		t.Run(fmt.Sprintf("secure=%v", secure), func(t *testing.T) {
			s := newAuthServer(t, func(d *Deps) { d.CookieSecure = secure })
			r := s.browser(t, "203.0.113.2").signup("flags@example.com", "", goodPassword)
			expect(t, r, http.StatusCreated)

			cookie := r.header.Get("Set-Cookie")
			// Security review I2: over https the cookie gets the __Host- prefix.
			name := "dc_session="
			if secure {
				name = "__Host-dc_session="
			}
			if !strings.HasPrefix(cookie, name) {
				t.Errorf("Set-Cookie %q should start with %q", cookie, name)
			}
			for _, part := range []string{"Path=/", "Max-Age=2592000", "HttpOnly", "SameSite=Lax"} {
				if !strings.Contains(cookie, part) {
					t.Errorf("Set-Cookie %q lacks %q", cookie, part)
				}
			}
			if strings.Contains(cookie, "Secure") != secure {
				t.Errorf("Set-Cookie %q: Secure present = %v, want %v", cookie, !secure, secure)
			}
		})
	}
}

func TestSignupPhoneSpellingsReachOneAccount(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	first := s.browser(t, "203.0.113.3")
	r := first.signup("98123 45678", "+91", goodPassword)
	expect(t, r, http.StatusCreated)
	if r.body["phone"] != "+919812345678" || r.body["email"] != nil {
		t.Fatalf("sign-up body %s, want phone +919812345678", r.raw)
	}
	id := r.body["id"]

	for _, spelling := range []string{"98123 45678", "098123 45678", "+91 98123 45678"} {
		b := s.browser(t, "203.0.113.4")
		l := b.login(spelling, "+91", goodPassword)
		expect(t, l, http.StatusOK)
		if l.body["id"] != id {
			t.Errorf("log-in with %q reached %v, want %v", spelling, l.body["id"], id)
		}
	}

	again := s.browser(t, "203.0.113.5").signup("+91 98123 45678", "+44", goodPassword)
	expectError(t, again, http.StatusConflict, "An account with this mobile number already exists.")
}

func TestSignupRejectsBadInput(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	b := s.browser(t, "203.0.113.6")

	expectError(t, b.signup("not an email@", "", goodPassword), 400, auth.ErrInvalidEmail.Error())
	expectError(t, b.signup("12345", "+91", goodPassword), 400, auth.ErrInvalidPhone.Error())
	expectError(t, b.signup("98123 45678", "91", goodPassword), 400, auth.ErrInvalidCountryCode.Error())
	expectError(t, b.signup("", "", goodPassword), 400, auth.ErrEmptyIdentifier.Error())
	expectError(t, b.signup("a@example.com", "", "short"), 400, auth.ErrPasswordTooShort.Error())
	expect(t, b.do("POST", "/api/auth/signup", map[string]any{"identifier": "a@example.com", "password": goodPassword, "handle": "Me"}), 400)
	expect(t, b.do("POST", "/api/auth/signup", map[string]any{"identifier": 42}), 400)
}

func TestSignupDuplicateEmail(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	expect(t, s.browser(t, "203.0.113.7").signup("magnus@example.com", "", goodPassword), http.StatusCreated)
	expectError(t, s.browser(t, "203.0.113.8").signup("MAGNUS@example.com", "", "another password"),
		http.StatusConflict, "An account with this email address already exists.")
}

// When the generated handle is taken, sign-up tries another; the unique index decides.
func TestSignupRetriesATakenHandle(t *testing.T) {
	t.Parallel()
	queue := []string{"BoldBishop482", "boldbishop482", "CalmKnight007"}
	s := newAuthServer(t, func(d *Deps) {
		d.NewHandle = func() (string, error) {
			h := queue[0]
			queue = queue[1:]
			return h, nil
		}
	})
	first := s.browser(t, "203.0.113.9").signup("first@example.com", "", goodPassword)
	expect(t, first, http.StatusCreated)
	second := s.browser(t, "203.0.113.10").signup("second@example.com", "", goodPassword)
	expect(t, second, http.StatusCreated)
	if second.body["handle"] != "CalmKnight007" {
		t.Errorf("second handle = %v, want CalmKnight007 (boldbishop482 collides in lower case)", second.body["handle"])
	}
}

// ---- Log-in ----

func TestLoginErrorsAreAllTheSame(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	expect(t, s.browser(t, "203.0.113.11").signup("magnus@example.com", "", goodPassword), http.StatusCreated)

	attempts := map[string][2]string{
		"wrong password":       {"magnus@example.com", "wrong password"},
		"unknown email":        {"nobody@example.com", goodPassword},
		"unknown phone":        {"98765 43210", goodPassword},
		"malformed identifier": {"@@@", goodPassword},
		"SQL injection":        {"' OR '1'='1' --", "' OR '1'='1' --"},
		"empty password":       {"magnus@example.com", ""},
	}
	for name, a := range attempts {
		t.Run(name, func(t *testing.T) {
			r := s.browser(t, "198.51.100."+strconv.Itoa(len(name))).login(a[0], "+91", a[1])
			expectError(t, r, http.StatusUnauthorized, genericLoginError)
			if r.header.Get("Set-Cookie") != "" {
				t.Error("a failed log-in set a cookie")
			}
		})
	}
}

func TestLoginThenLogout(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	b := s.browser(t, "203.0.113.12")
	expect(t, b.signup("magnus@example.com", "", goodPassword), http.StatusCreated)
	cookieBefore := b.http.Jar.Cookies(mustURL(t, s.url))

	out := b.do("POST", "/api/auth/logout", nil)
	expect(t, out, http.StatusNoContent)
	if !strings.Contains(out.header.Get("Set-Cookie"), "Max-Age=0") {
		t.Errorf("log-out should clear the cookie, got %q", out.header.Get("Set-Cookie"))
	}
	expectError(t, b.me(), http.StatusUnauthorized, "Log in to continue.")

	// The old cookie value no longer works either: the session row is gone.
	replay := s.browser(t, "203.0.113.12")
	replay.http.Jar.SetCookies(mustURL(t, s.url), cookieBefore)
	expect(t, replay.me(), http.StatusUnauthorized)

	in := b.login("magnus@example.com", "", goodPassword)
	expect(t, in, http.StatusOK)
	expect(t, b.me(), http.StatusOK)
}

func TestBotsCannotLogIn(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	hash, err := auth.HashPassword(goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(context.Background(),
		"INSERT INTO users (handle, email, password_hash, is_bot) VALUES ('RookBot', 'bot@example.com', $1, true)", hash); err != nil {
		t.Fatal(err)
	}
	expectError(t, s.browser(t, "203.0.113.13").login("bot@example.com", "", goodPassword), http.StatusUnauthorized, genericLoginError)
}

// ---- Sessions and /api/me ----

func TestMeNeedsASession(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	b := s.browser(t, "203.0.113.14")

	expectError(t, b.me(), http.StatusUnauthorized, "Log in to continue.")
	expectError(t, b.do("PATCH", "/api/me", map[string]string{"handle": "Hacker"}), http.StatusUnauthorized, "Log in to continue.")
	expectError(t, b.do("POST", "/api/me/password", map[string]string{"currentPassword": "x", "newPassword": "yyyyyyyy"}),
		http.StatusUnauthorized, "Log in to continue.")

	// A made-up cookie is no session.
	b.http.Jar.SetCookies(mustURL(t, s.url), []*http.Cookie{{Name: "dc_session", Value: "made-up"}})
	expect(t, b.me(), http.StatusUnauthorized)
}

func TestExpiredSessionCountsAsNone(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	b := s.browser(t, "203.0.113.15")
	expect(t, b.signup("magnus@example.com", "", goodPassword), http.StatusCreated)
	if _, err := s.pool.Exec(context.Background(), "UPDATE sessions SET expires_at = now() - interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	expect(t, b.me(), http.StatusUnauthorized)
}

func TestRename(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	magnus := s.browser(t, "203.0.113.16")
	expect(t, magnus.signup("magnus@example.com", "", goodPassword), http.StatusCreated)
	hikaru := s.browser(t, "203.0.113.17")
	expect(t, hikaru.signup("hikaru@example.com", "", goodPassword), http.StatusCreated)
	expect(t, hikaru.do("PATCH", "/api/me", map[string]string{"handle": "Hikaru"}), http.StatusOK)

	r := magnus.do("PATCH", "/api/me", map[string]string{"handle": "Magnus"})
	expect(t, r, http.StatusOK)
	if r.body["handle"] != "Magnus" {
		t.Errorf("handle = %v, want Magnus", r.body["handle"])
	}
	expectError(t, magnus.do("PATCH", "/api/me", map[string]string{"handle": "hIKARU"}), http.StatusConflict, "That handle is taken.")
	expectError(t, magnus.do("PATCH", "/api/me", map[string]string{"handle": "9lives"}), http.StatusBadRequest, auth.ErrHandleFormat.Error())
	expectError(t, magnus.do("PATCH", "/api/me", map[string]string{"handle": "Admin"}), http.StatusBadRequest, auth.ErrHandleReserved.Error())
	expect(t, magnus.do("PATCH", "/api/me", map[string]string{"handle": "MAGNUS"}), http.StatusOK)
}

// There is no way to name another user: the only account routes are /api/me.
func TestNoRouteTakesAUserID(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	magnus := s.browser(t, "203.0.113.18")
	expect(t, magnus.signup("magnus@example.com", "", goodPassword), http.StatusCreated)
	hikaru := s.browser(t, "203.0.113.19")
	h := hikaru.signup("hikaru@example.com", "", goodPassword)
	hikaruID := h.body["id"].(string)

	expect(t, magnus.do("PATCH", "/api/me", map[string]string{"handle": "Renamed", "id": hikaruID}), http.StatusBadRequest)
	expect(t, magnus.do("GET", "/api/users/"+hikaruID, nil), http.StatusNotFound)
	if r := magnus.do("PATCH", "/api/users/"+hikaruID, map[string]string{"handle": "Renamed"}); r.status != 404 && r.status != 405 {
		t.Errorf("PATCH /api/users/{id} = %d, want 404 or 405: no such route", r.status)
	}
	if me := hikaru.me(); me.body["handle"] != h.body["handle"] {
		t.Errorf("Hikaru's handle changed to %v", me.body["handle"])
	}
}

func TestChangePasswordEndsOtherSessions(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	laptop := s.browser(t, "203.0.113.20")
	expect(t, laptop.signup("magnus@example.com", "", goodPassword), http.StatusCreated)
	phone := s.browser(t, "203.0.113.21")
	expect(t, phone.login("magnus@example.com", "", goodPassword), http.StatusOK)

	expectError(t, laptop.do("POST", "/api/me/password", map[string]string{"currentPassword": "wrong one", "newPassword": "a new password"}),
		http.StatusForbidden, "Current password is wrong.")
	expectError(t, laptop.do("POST", "/api/me/password", map[string]string{"currentPassword": goodPassword, "newPassword": "short"}),
		http.StatusBadRequest, auth.ErrPasswordTooShort.Error())

	oldCookies := laptop.http.Jar.Cookies(mustURL(t, s.url))
	changed := laptop.do("POST", "/api/me/password", map[string]string{"currentPassword": goodPassword, "newPassword": "a new password"})
	expect(t, changed, http.StatusNoContent)
	if !strings.Contains(changed.header.Get("Set-Cookie"), "dc_session=") {
		t.Error("a password change should send a fresh session cookie")
	}
	expect(t, laptop.me(), http.StatusOK)          // this browser stays logged in, on a new token
	expect(t, phone.me(), http.StatusUnauthorized) // the other session ended

	// Security review L2: the token this browser used before the change is dead too.
	stale := s.browser(t, "203.0.113.20")
	stale.http.Jar.SetCookies(mustURL(t, s.url), oldCookies)
	expect(t, stale.me(), http.StatusUnauthorized)

	other := s.browser(t, "203.0.113.22")
	expectError(t, other.login("magnus@example.com", "", goodPassword), http.StatusUnauthorized, genericLoginError)
	expect(t, other.login("magnus@example.com", "", "a new password"), http.StatusOK)
}

// ---- What the database holds ----

func TestNoPlainSecretsInTheDatabase(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	r := s.browser(t, "203.0.113.23").signup("magnus@example.com", "", goodPassword)
	expect(t, r, http.StatusCreated)

	var hash string
	if err := s.pool.QueryRow(context.Background(), "SELECT password_hash FROM users WHERE NOT is_bot").Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") || strings.Contains(hash, goodPassword) {
		t.Errorf("stored password_hash %q is not an argon2id hash", hash)
	}

	token := cookieValue(r.header.Get("Set-Cookie"))
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256(raw)
	var stored []byte
	if err := s.pool.QueryRow(context.Background(), "SELECT token_hash FROM sessions").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, want[:]) || bytes.Contains(stored, raw) || strings.Contains(string(stored), token) {
		t.Error("sessions.token_hash is not the SHA-256 of the cookie's token")
	}
}

// ---- Rate limits ----

func TestEleventhWrongPasswordIsRateLimited(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	expect(t, s.browser(t, "203.0.113.24").signup("magnus@example.com", "", goodPassword), http.StatusCreated)

	for i := range 10 {
		// A different IP each time: the per-identifier limit must still apply.
		b := s.browser(t, fmt.Sprintf("192.0.2.%d", i+1))
		expectError(t, b.login("magnus@example.com", "", "wrong password"), http.StatusUnauthorized, genericLoginError)
	}
	eleventh := s.browser(t, "192.0.2.99").login("magnus@example.com", "", goodPassword)
	expect(t, eleventh, http.StatusTooManyRequests)
	retry, err := strconv.Atoi(eleventh.header.Get("Retry-After"))
	if err != nil || retry < 1 || retry > 15*60 {
		t.Errorf("Retry-After = %q, want 1 to 900 seconds", eleventh.header.Get("Retry-After"))
	}
	// Other accounts are unaffected.
	expectError(t, s.browser(t, "192.0.2.100").login("other@example.com", "", "whatever1"), http.StatusUnauthorized, genericLoginError)
}

func TestSuccessfulLoginResetsTheCount(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	b := s.browser(t, "203.0.113.25")
	expect(t, b.signup("magnus@example.com", "", goodPassword), http.StatusCreated)
	for range 9 {
		expect(t, b.login("magnus@example.com", "", "wrong password"), http.StatusUnauthorized)
	}
	expect(t, b.login("magnus@example.com", "", goodPassword), http.StatusOK)
	for range 10 {
		expect(t, b.login("magnus@example.com", "", "wrong password"), http.StatusUnauthorized)
	}
}

func TestFiftyFailuresPerIP(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	b := s.browser(t, "203.0.113.26")
	for i := range 50 {
		expect(t, b.login(fmt.Sprintf("user%d@example.com", i), "", "wrong password"), http.StatusUnauthorized)
	}
	expect(t, b.login("user99@example.com", "", "wrong password"), http.StatusTooManyRequests)
	expect(t, s.browser(t, "203.0.113.27").login("user99@example.com", "", "wrong password"), http.StatusUnauthorized)
}

func TestTenSignupsPerIPPerHour(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	b := s.browser(t, "203.0.113.28")
	for i := range 10 {
		expect(t, b.signup(fmt.Sprintf("player%d@example.com", i), "", goodPassword), http.StatusCreated)
	}
	r := b.signup("player10@example.com", "", goodPassword)
	expect(t, r, http.StatusTooManyRequests)
	if r.header.Get("Retry-After") == "" {
		t.Error("429 without Retry-After")
	}
	expect(t, s.browser(t, "203.0.113.29").signup("player10@example.com", "", goodPassword), http.StatusCreated)
}

// Guessing through "change password" counts against the same account limit.
func TestWrongCurrentPasswordsCountTowardTheLimit(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	b := s.browser(t, "203.0.113.30")
	expect(t, b.signup("magnus@example.com", "", goodPassword), http.StatusCreated)
	for range 10 {
		expect(t, b.do("POST", "/api/me/password", map[string]string{"currentPassword": "guess", "newPassword": "a new password"}),
			http.StatusForbidden)
	}
	expect(t, b.do("POST", "/api/me/password", map[string]string{"currentPassword": goodPassword, "newPassword": "a new password"}),
		http.StatusTooManyRequests)
	expect(t, s.browser(t, "203.0.113.31").login("magnus@example.com", "", goodPassword), http.StatusTooManyRequests)
}

// Off Railway the X-Real-IP header is the client's own claim, so it is ignored.
func TestSpoofedRealIPIsIgnoredOffRailway(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t, func(d *Deps) { d.TrustRealIP = false })
	for i := range 50 {
		b := s.browser(t, fmt.Sprintf("10.0.0.%d", i+1)) // a fresh fake IP each time
		expect(t, b.login(fmt.Sprintf("user%d@example.com", i), "", "wrong password"), http.StatusUnauthorized)
	}
	expect(t, s.browser(t, "10.0.1.1").login("user99@example.com", "", "wrong password"), http.StatusTooManyRequests)
}

// ---- helpers ----

func cookieValue(setCookie string) string {
	value, _, _ := strings.Cut(strings.TrimPrefix(setCookie, "dc_session="), ";")
	return value
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// Security review M1: 40 wrong passwords sent at the same moment used to get
// 17 guesses past a limit of 10, because each request checked the limit
// before any of them had been counted.
func TestSimultaneousGuessesStillStopAtTen(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	expect(t, s.browser(t, "203.0.113.40").signup("magnus@example.com", "", goodPassword), http.StatusCreated)

	statuses := make(chan int, 40)
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := s.browser(t, fmt.Sprintf("198.18.0.%d", i+1))
			statuses <- b.login("magnus@example.com", "", fmt.Sprintf("guess %d", i)).status
		}()
	}
	wg.Wait()
	close(statuses)

	counts := map[int]int{}
	for status := range statuses {
		counts[status]++
	}
	if counts[http.StatusUnauthorized] != 10 || counts[http.StatusTooManyRequests] != 30 {
		t.Errorf("got %v, want exactly 10 × 401 (guesses checked) and 30 × 429", counts)
	}
}

// Security review M2: argon2id work is capped. With the only slot taken, a
// log-in waits briefly and then gets 503 instead of piling up in memory.
func TestBusyServerAnswers503(t *testing.T) {
	t.Parallel()
	gate := workgate.New(1)
	s := newAuthServer(t, func(d *Deps) {
		d.HashGate = gate
		d.HashWait = 100 * time.Millisecond
	})
	expect(t, s.browser(t, "203.0.113.41").signup("magnus@example.com", "", goodPassword), http.StatusCreated)

	release := make(chan struct{})
	held := make(chan struct{})
	go gate.Do(context.Background(), func() { close(held); <-release })
	<-held

	busy := s.browser(t, "203.0.113.42").login("magnus@example.com", "", goodPassword)
	expectError(t, busy, http.StatusServiceUnavailable, "The server is busy. Please try again in a moment.")
	if busy.header.Get("Retry-After") == "" {
		t.Error("503 without Retry-After")
	}
	expect(t, s.browser(t, "203.0.113.43").signup("hikaru@example.com", "", goodPassword), http.StatusServiceUnavailable)

	close(release)
	expect(t, s.browser(t, "203.0.113.44").login("magnus@example.com", "", goodPassword), http.StatusOK)
}

// Security review L3: logging in again from a browser that already has a
// session replaces that session rather than leaving its row behind.
func TestLoginAgainReplacesThisBrowsersSession(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t)
	b := s.browser(t, "203.0.113.45")
	expect(t, b.signup("magnus@example.com", "", goodPassword), http.StatusCreated)
	first := b.http.Jar.Cookies(mustURL(t, s.url))

	expect(t, b.login("magnus@example.com", "", goodPassword), http.StatusOK)
	expect(t, b.login("magnus@example.com", "", goodPassword), http.StatusOK)

	var rows int
	if err := s.pool.QueryRow(context.Background(), "SELECT count(*) FROM sessions").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Errorf("%d session rows after three log-ins from one browser, want 1", rows)
	}
	stale := s.browser(t, "203.0.113.45")
	stale.http.Jar.SetCookies(mustURL(t, s.url), first)
	expect(t, stale.me(), http.StatusUnauthorized)
	expect(t, b.me(), http.StatusOK)
}

// The __Host- cookie set over https is also the one read back.
func TestSecureCookieRoundTrip(t *testing.T) {
	t.Parallel()
	s := newAuthServer(t, func(d *Deps) { d.CookieSecure = true })
	r := s.browser(t, "203.0.113.46").signup("magnus@example.com", "", goodPassword)
	expect(t, r, http.StatusCreated)
	nameValue, _, _ := strings.Cut(r.header.Get("Set-Cookie"), ";")

	// The cookie jar will not send a Secure cookie over the test's plain http,
	// so send it by hand, as a browser would over https.
	req, _ := http.NewRequest("GET", s.url+"/api/me", nil)
	req.Header.Set("Cookie", nameValue)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("GET /api/me with %q = %d, want 200", strings.SplitN(nameValue, "=", 2)[0], res.StatusCode)
	}
}
