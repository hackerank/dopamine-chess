package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/hackerank/dopamine-chess/server/internal/auth"
	"github.com/hackerank/dopamine-chess/server/internal/ratelimit"
	"github.com/hackerank/dopamine-chess/server/internal/store"
)

const (
	// maxAuthBody caps account request bodies; real ones are a few hundred bytes.
	maxAuthBody = 4 << 10
	// maxHandleAttempts bounds sign-up's retries when a generated handle is taken.
	maxHandleAttempts = 5

	// One message for every log-in failure, so the response never says
	// whether the account exists or only the password was wrong.
	msgWrongCredentials = "Wrong email, mobile number or password."
	msgInternal         = "Something went wrong. Please try again."
	msgEmailTaken       = "An account with this email address already exists."
	msgPhoneTaken       = "An account with this mobile number already exists."
	msgHandleTaken      = "That handle is taken."
	msgWrongCurrent     = "Current password is wrong."
	msgBusy             = "The server is busy. Please try again in a moment."
)

type credentialsRequest struct {
	Identifier  string `json:"identifier"`
	CountryCode string `json:"countryCode"`
	Password    string `json:"password"`
}

type renameRequest struct {
	Handle string `json:"handle"`
}

type passwordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

// meResponse is the account as the owner sees it. It never includes the
// password hash; email and phone are null when absent.
type meResponse struct {
	ID        string    `json:"id"`
	Handle    string    `json:"handle"`
	Email     *string   `json:"email"`
	Phone     *string   `json:"phone"`
	CreatedAt time.Time `json:"createdAt"`
}

func toMe(u store.User) meResponse {
	return meResponse{ID: u.ID, Handle: u.Handle, Email: u.Email, Phone: u.Phone, CreatedAt: u.CreatedAt}
}

// signup creates an account with a generated handle and logs it in.
func (a *api) signup(w http.ResponseWriter, r *http.Request) {
	// Every attempt counts, so the 409 for a taken email cannot be used to
	// test thousands of addresses quickly.
	if !a.take(w, a.limits.SignupPerIP, a.clientIP(r)) {
		return
	}

	var req credentialsRequest
	if !a.decode(w, r, &req) {
		return
	}
	id, err := auth.NormalizeIdentifier(req.Identifier, req.CountryCode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var hash string
	var hashErr error
	if !a.argon(w, r, func() { hash, hashErr = auth.HashPassword(req.Password) }) {
		return
	}
	if hashErr != nil {
		a.fail(w, r, "hashing password", hashErr)
		return
	}

	user, err := a.createUser(r.Context(), id, hash)
	switch {
	case errors.Is(err, store.ErrEmailTaken):
		writeError(w, http.StatusConflict, msgEmailTaken)
		return
	case errors.Is(err, store.ErrPhoneTaken):
		writeError(w, http.StatusConflict, msgPhoneTaken)
		return
	case err != nil:
		a.fail(w, r, "creating user", err)
		return
	}

	if a.startSession(w, r, user.ID) {
		a.writeJSON(w, http.StatusCreated, toMe(user))
	}
}

// createUser inserts the user with a generated handle, trying a new handle
// when the unique index says the last one is taken.
func (a *api) createUser(ctx context.Context, id auth.Identifier, hash string) (store.User, error) {
	for range maxHandleAttempts {
		handle, err := a.newHandle()
		if err != nil {
			return store.User{}, fmt.Errorf("generating handle: %w", err)
		}
		user, err := a.store.CreateUser(ctx, handle, id, hash)
		if errors.Is(err, store.ErrHandleTaken) {
			continue
		}
		return user, err
	}
	return store.User{}, fmt.Errorf("no free handle after %d attempts", maxHandleAttempts)
}

// login checks credentials and starts a session. Every failure gets the same
// 401, and an unknown account still costs one argon2id verification, so
// neither the message nor the timing reveals which accounts exist.
func (a *api) login(w http.ResponseWriter, r *http.Request) {
	ip := a.clientIP(r)
	var req credentialsRequest
	if !a.decode(w, r, &req) {
		return
	}

	id, idErr := auth.NormalizeIdentifier(req.Identifier, req.CountryCode)
	idKey := ""
	if idErr == nil {
		idKey = identifierKey(id)
	}
	// Count the attempt before checking the password, in one step per limit,
	// so simultaneous guesses cannot slip past (see ratelimit.Take). A
	// successful log-in gives its attempts back below.
	if !a.take(w, a.limits.LoginPerIP, ip) {
		return
	}
	if idKey != "" && !a.take(w, a.limits.LoginPerIdentifier, idKey) {
		a.limits.LoginPerIP.Undo(ip)
		return
	}

	var user store.User
	var hash string
	found := false
	if idErr == nil {
		u, h, err := a.store.Credentials(r.Context(), id)
		switch {
		case err == nil:
			user, hash, found = u, h, true
		case !errors.Is(err, store.ErrNotFound):
			a.fail(w, r, "finding user", err)
			return
		}
	}

	match := false
	var verifyErr error
	if !a.argon(w, r, func() {
		if found {
			match, verifyErr = auth.VerifyPassword(req.Password, hash)
		} else {
			auth.DummyVerify(req.Password)
		}
	}) {
		return
	}
	if verifyErr != nil {
		a.fail(w, r, "verifying password", verifyErr)
		return
	}

	if !match {
		// Already counted above. No identifier or password goes into the log:
		// both are personal data.
		writeError(w, http.StatusUnauthorized, msgWrongCredentials)
		return
	}

	// The limits count failures: give this attempt back, and start the
	// account's count again (the limit is on failures in a row).
	a.limits.LoginPerIdentifier.Reset(idKey)
	a.limits.LoginPerIP.Undo(ip)
	if a.startSession(w, r, user.ID) {
		a.writeJSON(w, http.StatusOK, toMe(user))
	}
}

// logout ends the session on the server, then in the browser.
func (a *api) logout(w http.ResponseWriter, r *http.Request) {
	if s, ok := sessionFrom(r.Context()); ok {
		if err := a.store.DeleteSession(r.Context(), s.tokenHash); err != nil {
			a.fail(w, r, "deleting session", err)
			return
		}
	}
	a.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) me(w http.ResponseWriter, r *http.Request) {
	s, _ := sessionFrom(r.Context())
	a.writeJSON(w, http.StatusOK, toMe(s.user))
}

// rename changes the caller's own handle. The account comes from the session,
// never from the request, so nobody can rename someone else.
func (a *api) rename(w http.ResponseWriter, r *http.Request) {
	s, _ := sessionFrom(r.Context())
	var req renameRequest
	if !a.decode(w, r, &req) {
		return
	}
	if err := auth.ValidateHandle(req.Handle); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	user, err := a.store.RenameUser(r.Context(), s.user.ID, req.Handle)
	switch {
	case errors.Is(err, store.ErrHandleTaken):
		writeError(w, http.StatusConflict, msgHandleTaken)
	case err != nil:
		a.fail(w, r, "renaming user", err)
	default:
		a.writeJSON(w, http.StatusOK, toMe(user))
	}
}

// changePassword needs the current password, then ends every session and
// gives this browser a fresh one.
// Wrong guesses count against the account's log-in limit, so a stolen session
// cannot be used to brute-force the password.
func (a *api) changePassword(w http.ResponseWriter, r *http.Request) {
	s, _ := sessionFrom(r.Context())
	var req passwordRequest
	if !a.decode(w, r, &req) {
		return
	}
	if err := auth.ValidatePassword(req.NewPassword); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// This is a password guess like a log-in: count it against every way the
	// account can log in, before checking.
	keys := accountKeys(s.user)
	for i, key := range keys {
		if !a.take(w, a.limits.LoginPerIdentifier, key) {
			for _, taken := range keys[:i] {
				a.limits.LoginPerIdentifier.Undo(taken)
			}
			return
		}
	}

	hash, err := a.store.PasswordHash(r.Context(), s.user.ID)
	if err != nil {
		a.fail(w, r, "reading password hash", err)
		return
	}
	var ok bool
	var verifyErr error
	if !a.argon(w, r, func() { ok, verifyErr = auth.VerifyPassword(req.CurrentPassword, hash) }) {
		return
	}
	if verifyErr != nil {
		a.fail(w, r, "verifying password", verifyErr)
		return
	}
	if !ok {
		writeError(w, http.StatusForbidden, msgWrongCurrent) // already counted
		return
	}
	for _, key := range keys {
		a.limits.LoginPerIdentifier.Reset(key)
	}

	var newHash string
	var hashErr error
	if !a.argon(w, r, func() { newHash, hashErr = auth.HashPassword(req.NewPassword) }) {
		return
	}
	if hashErr != nil {
		a.fail(w, r, "hashing password", hashErr)
		return
	}
	// A fresh token for this browser: every older token, including the one
	// this request came with, stops working (security review L2).
	token, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		a.fail(w, r, "creating session token", err)
		return
	}
	if err := a.store.ChangePassword(r.Context(), s.user.ID, newHash, tokenHash, time.Now().Add(sessionLifetime)); err != nil {
		a.fail(w, r, "changing password", err)
		return
	}
	a.setSessionCookie(w, token)
	w.WriteHeader(http.StatusNoContent)
}

// startSession creates a session row and sets its cookie. It reports false
// (having already answered) if that failed.
func (a *api) startSession(w http.ResponseWriter, r *http.Request, userID string) bool {
	ctx := r.Context()
	// This browser's previous session, if any, ends here: its cookie is about
	// to be replaced, so its row would only linger (security review L3).
	if old, ok := sessionFrom(ctx); ok {
		if err := a.store.DeleteSession(ctx, old.tokenHash); err != nil {
			a.fail(w, r, "ending the previous session", err)
			return false
		}
	}
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		a.fail(w, r, "creating session token", err)
		return false
	}
	if err := a.store.CreateSession(ctx, userID, hash, time.Now().Add(sessionLifetime)); err != nil {
		a.fail(w, r, "creating session", err)
		return false
	}
	a.setSessionCookie(w, token)
	return true
}

// identifierKey is the rate-limit key for a normalised identifier.
func identifierKey(id auth.Identifier) string {
	return string(id.Kind) + ":" + id.Value
}

// accountKeys are the rate-limit keys a user can log in with.
func accountKeys(u store.User) []string {
	var keys []string
	if u.Email != nil {
		keys = append(keys, identifierKey(auth.Identifier{Kind: auth.KindEmail, Value: *u.Email}))
	}
	if u.Phone != nil {
		keys = append(keys, identifierKey(auth.Identifier{Kind: auth.KindPhone, Value: *u.Phone}))
	}
	return keys
}

// argon runs one argon2id job (hash or verify) through the hash gate. If no
// slot frees up within hashWait it answers 503 and reports false: a burst of
// log-ins then waits or is turned away instead of exhausting memory.
func (a *api) argon(w http.ResponseWriter, r *http.Request, job func()) bool {
	ctx, cancel := context.WithTimeout(r.Context(), a.hashWait)
	defer cancel()
	if err := a.hashGate.Do(ctx, job); err != nil {
		w.Header().Set("Retry-After", "5")
		writeError(w, http.StatusServiceUnavailable, msgBusy)
		return false
	}
	return true
}

// take records an attempt against l for key, or answers 429 with Retry-After
// and reports false when the limit is reached.
func (a *api) take(w http.ResponseWriter, l *ratelimit.Limiter, key string) bool {
	ok, wait := l.Take(key)
	if ok {
		return true
	}
	seconds := max(1, int(math.Ceil(wait.Seconds())))
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	writeError(w, http.StatusTooManyRequests, "Too many attempts. Try again in "+humanWait(seconds)+".")
	return false
}

func humanWait(seconds int) string {
	if seconds < 60 {
		return plural(seconds, "second")
	}
	return plural((seconds+59)/60, "minute")
}

func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return strconv.Itoa(n) + " " + unit + "s"
}

// decode reads a small JSON body into dst, answering 400 or 413 itself.
func (a *api) decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBody)
	if err := decodeStrict(r.Body, dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "Request body too large.")
			return false
		}
		writeError(w, http.StatusBadRequest, "Invalid request body.")
		return false
	}
	return true
}

// decodeStrict reads exactly one JSON object with no unknown fields.
func decodeStrict(body io.Reader, dst any) error {
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("unexpected data after the JSON object")
		}
		return err
	}
	return nil
}

// fail logs an unexpected error and answers a generic 500: details stay in the log.
func (a *api) fail(w http.ResponseWriter, r *http.Request, doing string, err error) {
	a.logger.ErrorContext(r.Context(), doing, "err", err)
	writeError(w, http.StatusInternalServerError, msgInternal)
}

// writeError sends {"error": message}.
func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorResponse{Error: message})
}
