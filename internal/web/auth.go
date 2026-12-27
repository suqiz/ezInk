package web

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"strings"
	"time"

	"ezink/internal/auth"
)

func equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func (a *App) cookie(w http.ResponseWriter, name, value, p string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: p, HttpOnly: true, Secure: a.Config.Mode == "production", SameSite: http.SameSiteStrictMode, MaxAge: age})
}
func (a *App) loginGet(w http.ResponseWriter, r *http.Request) {
	token := auth.Token()
	a.cookie(w, "ezink_login", token, "/admin/login", 600)
	p := page{Title: "Log In", CSRF: token}
	if r.URL.Query().Get("changed") == "1" {
		p.Message = "Account updated. Sign in with your new credentials."
	}
	if r.URL.Query().Get("restored") == "1" {
		p.Message = "Site restored. Sign in with the administrator credentials from the backup."
	}
	a.show(w, "login", p)
}
func (a *App) loginPost(w http.ResponseWriter, r *http.Request) {
	c, e := r.Cookie("ezink_login")
	if e != nil || len(c.Value) != 43 || !equal(c.Value, r.FormValue("csrf")) {
		http.Error(w, "Invalid CSRF token", 403)
		return
	}
	host, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil {
		host = r.RemoteAddr
	}
	// The production proxy must overwrite X-Real-IP. The listener is loopback-only.
	if a.Config.Mode == "production" && net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback() {
		if ip := net.ParseIP(r.Header.Get("X-Real-IP")); ip != nil {
			host = ip.String()
		}
	}
	a.rateMu.Lock()
	now := time.Now()
	for k, v := range a.attempts {
		if now.After(v.Until) {
			delete(a.attempts, k)
		}
	}
	lim := a.attempts[host]
	if lim.Until.IsZero() {
		lim.Until = now.Add(time.Minute)
	}
	lim.Count++
	a.attempts[host] = lim
	blocked := lim.Count > 5
	a.rateMu.Unlock()
	if blocked {
		http.Error(w, "Too many attempts", 429)
		return
	}
	a.writes.Lock()
	defer a.writes.Unlock()
	user, hash, e := a.Store.User()
	if e != nil || !auth.VerifyPassword(hash, r.FormValue("password")) || !equal(user, r.FormValue("username")) {
		http.Error(w, "Invalid credentials. Reload the login page to try again.", 401)
		return
	}
	a.rateMu.Lock()
	delete(a.attempts, host)
	a.rateMu.Unlock()
	if old, e := r.Cookie("ezink_session"); e == nil {
		a.Store.SessionDelete(auth.Digest(old.Value))
	}
	token, csrf := auth.Token(), auth.Token()
	if e = a.Store.SessionPut(auth.Digest(token), csrf, time.Now().UTC().Add(12*time.Hour).Format(time.RFC3339Nano)); e != nil {
		fail(w, e)
		return
	}
	a.cookie(w, "ezink_session", token, "/admin", 43200)
	a.cookie(w, "ezink_login", "", "/admin/login", -1)
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

type contextKey struct{}
type session struct{ CSRF, Hash string }

func (a *App) authenticated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			a.writes.Lock()
			defer a.writes.Unlock()
		}
		c, e := r.Cookie("ezink_session")
		if e != nil {
			if r.Method == "GET" || r.Method == "HEAD" {
				http.Redirect(w, r, "/admin/login", 303)
			} else {
				http.Error(w, "Authentication required", 401)
			}
			return
		}
		hash := auth.Digest(c.Value)
		csrf, e := a.Store.SessionGet(hash)
		if e != nil {
			a.cookie(w, "ezink_session", "", "/admin", -1)
			if r.Method == "GET" || r.Method == "HEAD" {
				http.Redirect(w, r, "/admin/login", 303)
			} else {
				http.Error(w, "Session expired", 401)
			}
			return
		}
		if r.Method == "POST" {
			if !equal(csrf, r.FormValue("csrf")) {
				http.Error(w, "Invalid CSRF token", 403)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), contextKey{}, session{csrf, hash})))
	})
}
func sess(r *http.Request) session { return r.Context().Value(contextKey{}).(session) }
func basePage(r *http.Request, title string) page {
	return page{Title: title, Logged: true, CSRF: sess(r).CSRF}
}
func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if e := a.Store.SessionDelete(sess(r).Hash); e != nil {
		fail(w, e)
		return
	}
	a.cookie(w, "ezink_session", "", "/admin", -1)
	http.Redirect(w, r, "/admin/login", 303)
}
func (a *App) accountGet(w http.ResponseWriter, r *http.Request) {
	p := basePage(r, "Admin Account")
	user, _, e := a.Store.User()
	if e != nil {
		fail(w, e)
		return
	}
	p.Username = user
	a.show(w, "account", p)
}
func (a *App) accountPost(w http.ResponseWriter, r *http.Request) {
	user, oldHash, e := a.Store.User()
	if e != nil {
		fail(w, e)
		return
	}
	p := basePage(r, "Admin Account")
	p.Username = strings.TrimSpace(r.FormValue("username"))
	invalid := func(message string) {
		p.Message = message
		a.show(w, "account", p)
	}
	if !auth.ValidUsername(p.Username) {
		invalid("Enter a valid username of at most 100 bytes.")
		return
	}
	if !auth.VerifyPassword(oldHash, r.FormValue("current_password")) {
		invalid("The current password is incorrect.")
		return
	}
	password := r.FormValue("password")
	if password != r.FormValue("confirm_password") {
		invalid("The new passwords do not match.")
		return
	}
	hash := oldHash
	if password != "" {
		hash, e = auth.HashPassword(password)
		if e != nil {
			invalid("The new password must contain 12 to 1024 bytes.")
			return
		}
	}
	if p.Username == user && password == "" {
		invalid("No account changes were made.")
		return
	}
	if e = a.Store.UpdateUser(p.Username, hash, oldHash); e != nil {
		fail(w, e)
		return
	}
	a.cookie(w, "ezink_session", "", "/admin", -1)
	http.Redirect(w, r, "/admin/login?changed=1", http.StatusSeeOther)
}
