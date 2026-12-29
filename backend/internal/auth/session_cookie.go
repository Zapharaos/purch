package auth

import (
	"net/http"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/utils"
)

const sessionCookie = "purch_session"

// setSessionCookie gives the JWT to the browser out of reach of JavaScript. An empty one removes it.
func setSessionCookie(w http.ResponseWriter, token string) {
	maxAge := int(sessionTTL.Seconds())
	if token == "" {
		maxAge = -1
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/api", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: strings.HasPrefix(utils.BaseURL(""), "https://"),
	})
}

// ClearSessionCookie signs the browser out.
func ClearSessionCookie(w http.ResponseWriter) {
	setSessionCookie(w, "")
}

// renderLogin answers a login step. The JWT goes in the cookie, and in the body for scripts only:
// a browser always sends one of these headers with a POST, and no page can remove them.
func renderLogin(w http.ResponseWriter, r *http.Request, answer JwtToken) {
	if answer.Token != "" {
		setSessionCookie(w, answer.Token)
		if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
			answer.Token = ""
		}
	}
	render.JSON(w, r, answer)
}
