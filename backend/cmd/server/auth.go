package main

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookie   = "daosanlin_session"
	sessionLifetime = 7 * 24 * time.Hour
	tokenSize       = 32
)

// Login still does bcrypt work when the address is absent or has no password.
var dummyPasswordHash = []byte("$2y$10$4ynDa.0TXOjXBWAY2WhBdOJG8ASJ231gYHTpUsoF5umJEh9iqXLu.")

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func normalizeEmail(raw string) string {
	address := strings.ToLower(strings.TrimSpace(raw))
	if len(address) > 254 {
		return ""
	}
	for _, c := range address {
		if c < 33 || c > 126 {
			return ""
		}
	}
	parsed, err := mail.ParseAddress(address)
	if err != nil || parsed.Address != address {
		return ""
	}
	return address
}

func validPassword(password string) bool {
	return len(password) >= 8 && len(password) <= 72
}

func newSession() session {
	var token [tokenSize]byte
	rand.Read(token[:])
	return session{
		token:     base64.RawURLEncoding.EncodeToString(token[:]),
		hash:      sha256.Sum256(token[:]),
		expiresAt: time.Now().UTC().Add(sessionLifetime).Truncate(time.Second),
	}
}

func requestSessionHash(r *http.Request) []byte {
	c, err := r.Cookie(sessionCookie)
	if err != nil || len(c.Value) != base64.RawURLEncoding.EncodedLen(tokenSize) {
		return nil
	}
	token, err := base64.RawURLEncoding.Strict().DecodeString(c.Value)
	if err != nil {
		return nil
	}
	hash := sha256.Sum256(token)
	return hash[:]
}

func (app *application) writeSessionCookie(w http.ResponseWriter, active session) {
	cookie := &http.Cookie{
		Name:     sessionCookie,
		Value:    active.token,
		Path:     "/",
		HttpOnly: true,
		Secure:   app.secureCookie,
		SameSite: http.SameSiteLaxMode,
		Expires:  active.expiresAt,
		MaxAge:   int(sessionLifetime / time.Second),
	}
	if active.token == "" {
		cookie.Expires = time.Unix(0, 0).UTC()
		cookie.MaxAge = -1
	}
	http.SetCookie(w, cookie)
}

func (app *application) register(w http.ResponseWriter, r *http.Request) {
	var req credentials
	if !readJSON(w, r, 4<<10, &req) {
		return
	}
	email := normalizeEmail(req.Email)
	if email == "" || email == seedEmail {
		writeError(w, http.StatusBadRequest, "请输入有效邮箱地址")
		return
	}
	if !validPassword(req.Password) {
		writeError(w, http.StatusBadRequest, "密码长度应为 8 至 72 字节")
		return
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		app.internalError(w, "hash password", err)
		return
	}
	active := newSession()
	account, err := app.store.register(r.Context(), email, passwordHash, active, requestSessionHash(r))
	if errors.Is(err, errEmailTaken) {
		writeError(w, http.StatusConflict, "此邮箱已注册")
		return
	}
	if err != nil {
		app.internalError(w, "register user", err)
		return
	}
	app.writeSessionCookie(w, active)
	writeJSON(w, http.StatusCreated, account)
}

func (app *application) login(w http.ResponseWriter, r *http.Request) {
	var req credentials
	if !readJSON(w, r, 4<<10, &req) {
		return
	}
	email := normalizeEmail(req.Email)
	if email == "" || !validPassword(req.Password) {
		writeError(w, http.StatusUnauthorized, "邮箱或密码不正确")
		return
	}
	account, passwordHash, err := app.store.userCredentials(r.Context(), email)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		app.internalError(w, "lookup credentials", err)
		return
	}
	hasPassword := len(passwordHash) > 0
	if !hasPassword {
		passwordHash = dummyPasswordHash
	}
	if err := bcrypt.CompareHashAndPassword(passwordHash, []byte(req.Password)); err != nil || !hasPassword {
		writeError(w, http.StatusUnauthorized, "邮箱或密码不正确")
		return
	}
	active := newSession()
	if err := app.store.startSession(r.Context(), account.ID, active, requestSessionHash(r)); err != nil {
		app.internalError(w, "start session", err)
		return
	}
	app.writeSessionCookie(w, active)
	writeJSON(w, http.StatusOK, account)
}

func (app *application) requireUser(w http.ResponseWriter, r *http.Request) (user, bool) {
	hash := requestSessionHash(r)
	if hash == nil {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return user{}, false
	}
	account, err := app.store.sessionUser(r.Context(), hash)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return user{}, false
	}
	if err != nil {
		app.internalError(w, "read session", err)
		return user{}, false
	}
	return account, true
}

func (app *application) me(w http.ResponseWriter, r *http.Request) {
	if account, ok := app.requireUser(w, r); ok {
		writeJSON(w, http.StatusOK, account)
	}
}

func (app *application) logout(w http.ResponseWriter, r *http.Request) {
	if hash := requestSessionHash(r); hash != nil {
		if err := app.store.endSession(r.Context(), hash); err != nil {
			app.internalError(w, "end session", err)
			return
		}
	}
	app.writeSessionCookie(w, session{})
	w.WriteHeader(http.StatusNoContent)
}
