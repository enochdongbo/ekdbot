package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"ekdbot/control-plane/internal/auth"
)

const maxLoginRequestBody = 8 * 1024

func (s *Server) magicLinkRequest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, r, http.MethodPost)
		return
	}
	if s.login == nil || !s.login.Ready() {
		writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable", "Email sign-in is not configured.", requestIDFromContext(r.Context()))
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeProblem(w, r, http.StatusUnsupportedMediaType, "Unsupported Media Type", "Content-Type must be application/json.", requestIDFromContext(r.Context()))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginRequestBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var input struct {
		Email string `json:"email"`
	}
	if err := decoder.Decode(&input); err != nil {
		if writeLoginBodyTooLarge(w, r, err) {
			return
		}
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "The request body is invalid.", requestIDFromContext(r.Context()))
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if writeLoginBodyTooLarge(w, r, err) {
			return
		}
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "The request must contain one JSON object.", requestIDFromContext(r.Context()))
		return
	}
	if err := s.login.Request(r.Context(), input.Email); err != nil {
		s.logger.Error("magic link request failed", "request_id", requestIDFromContext(r.Context()), "error", err)
		writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable", "The sign-in email could not be sent.", requestIDFromContext(r.Context()))
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"message": "If the address is authorized, a sign-in link has been sent.",
	})
}

func writeLoginBodyTooLarge(w http.ResponseWriter, r *http.Request, err error) bool {
	var maxBytesError *http.MaxBytesError
	if !errors.As(err, &maxBytesError) {
		return false
	}
	writeProblem(w, r, http.StatusRequestEntityTooLarge, "Content Too Large", "The request body exceeds the allowed size.", requestIDFromContext(r.Context()))
	return true
}

func (s *Server) verifyMagicLink(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, r, http.MethodGet)
		return
	}
	if s.login == nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable", "Email sign-in is not configured.", requestIDFromContext(r.Context()))
		return
	}
	if len(r.URL.Query()["token"]) != 1 {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "The sign-in link is invalid or expired.", requestIDFromContext(r.Context()))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	session, err := s.login.Verify(r.Context(), r.URL.Query().Get("token"))
	if errors.Is(err, auth.ErrInvalidMagicLink) {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "The sign-in link is invalid or expired.", requestIDFromContext(r.Context()))
		return
	}
	if err != nil {
		s.logger.Error("magic link verification failed", "request_id", requestIDFromContext(r.Context()), "error", err)
		writeProblem(w, r, http.StatusInternalServerError, "Internal Server Error", "The sign-in link could not be verified.", requestIDFromContext(r.Context()))
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    session.Token,
		Path:     "/",
		Expires:  session.ExpiresAt,
		MaxAge:   int(time.Until(session.ExpiresAt).Seconds()),
		HttpOnly: true,
		Secure:   s.secureCookie,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) currentSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, r, http.MethodGet)
		return
	}
	if s.login == nil {
		writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid session is required.", requestIDFromContext(r.Context()))
		return
	}
	cookie, err := r.Cookie(auth.SessionCookieName)
	if err != nil || cookie.Value == "" {
		writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid session is required.", requestIDFromContext(r.Context()))
		return
	}
	email, valid, err := s.login.LookupSession(r.Context(), cookie.Value)
	if err != nil {
		s.logger.Error("session lookup failed", "request_id", requestIDFromContext(r.Context()), "error", err)
		writeProblem(w, r, http.StatusInternalServerError, "Internal Server Error", "The session could not be checked.", requestIDFromContext(r.Context()))
		return
	}
	if !valid {
		writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid session is required.", requestIDFromContext(r.Context()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"email": email})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, r, http.MethodPost)
		return
	}
	if cookie, err := r.Cookie(auth.SessionCookieName); err == nil && cookie.Value != "" && s.login != nil {
		if err := s.login.RevokeSession(r.Context(), cookie.Value); err != nil {
			s.logger.Error("session revocation failed", "request_id", requestIDFromContext(r.Context()), "error", err)
			writeProblem(w, r, http.StatusInternalServerError, "Internal Server Error", "The session could not be revoked.", requestIDFromContext(r.Context()))
			return
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.secureCookie,
		SameSite: http.SameSiteLaxMode,
	})
	w.WriteHeader(http.StatusNoContent)
}
