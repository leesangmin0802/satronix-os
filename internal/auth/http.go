package auth

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const cookieName = "satronix_session"

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func respondError(w http.ResponseWriter, status int, code string) {
	respond(w, status, struct {
		Code string `json:"code"`
	}{Code: code})
}

func respondAuthError(w http.ResponseWriter, err error) {
	var locked LockedError
	switch {
	case errors.Is(err, ErrCredentials):
		respondError(w, http.StatusUnauthorized, "invalid_credentials")
	case errors.Is(err, ErrPassword):
		respondError(w, http.StatusBadRequest, "invalid_password")
	case errors.Is(err, ErrSession):
		respondError(w, http.StatusUnauthorized, "authentication_required")
	case errors.Is(err, ErrInitialPasswordRequired):
		respondError(w, http.StatusForbidden, "password_change_required")
	case errors.Is(err, ErrInitialPasswordCompleted):
		respondError(w, http.StatusForbidden, "initial_password_completed")
	case errors.Is(err, ErrSetupRequired):
		respondError(w, http.StatusForbidden, "setup_required")
	case errors.Is(err, ErrInvalidProfile):
		respondError(w, http.StatusBadRequest, "invalid_profile")
	case errors.As(err, &locked):
		w.Header().Set("Retry-After", strconv.Itoa(locked.RetryAfter))
		respondError(w, http.StatusTooManyRequests, "login_locked")
	default:
		respondError(w, http.StatusInternalServerError, "authentication_unavailable")
	}
}

func token(r *http.Request) string {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// TokenFromRequest returns the session cookie value carried by r.
func TokenFromRequest(r *http.Request) string {
	return token(r)
}

func setCookie(w http.ResponseWriter, r *http.Request, value string) {
	cookie := &http.Cookie{Name: cookieName, Value: value, Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: int(sessionLifetime.Seconds())}
	if value == "" {
		cookie.MaxAge = -1
		cookie.Expires = time.Unix(1, 0)
	}
	http.SetCookie(w, cookie)
}

// ClearCookie expires the administrator session cookie in the client browser.
func ClearCookie(w http.ResponseWriter, r *http.Request) {
	setCookie(w, r, "")
}

// Require JSON and a custom request header. Normal cross-origin HTML forms
// cannot send either; CrossOriginProtection also checks browser origin metadata.
func ReadJSONRequest(w http.ResponseWriter, r *http.Request, destination any) bool {
	return ReadJSONRequestLimit(w, r, destination, 4096)
}

func ReadJSONRequestLimit(w http.ResponseWriter, r *http.Request, destination any, limit int64) bool {
	if r.Header.Get("X-Satronix-Request") != "1" {
		respondError(w, http.StatusForbidden, "cross_origin_request")
		return false
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		respondError(w, http.StatusUnsupportedMediaType, "invalid_request")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		respondError(w, http.StatusBadRequest, "invalid_request")
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		respondError(w, http.StatusBadRequest, "invalid_request")
		return false
	}
	return true
}

func (s *Service) SessionForRequest(r *http.Request) SessionInfo {
	return s.Session(token(r))
}

func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/session", func(w http.ResponseWriter, r *http.Request) { respond(w, http.StatusOK, s.Session(token(r))) })
	mux.HandleFunc("POST /api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if !ReadJSONRequest(w, r, &request) {
			return
		}
		state, value, err := s.LoginFrom(request.Username, request.Password, token(r), r.RemoteAddr)
		if err != nil {
			if errors.Is(err, ErrCredentials) && s.OnLoginFailure != nil {
				s.OnLoginFailure(r.RemoteAddr)
			}
			respondAuthError(w, err)
			return
		}
		s.RecordClientIP(value, r.RemoteAddr)
		setCookie(w, r, value)
		respond(w, http.StatusOK, state)
	})
	mux.HandleFunc("POST /api/auth/initial-password", passwordHandler(s.SetInitialPassword))
	mux.HandleFunc("POST /api/auth/password", passwordHandler(s.ChangePassword))
	mux.HandleFunc("POST /api/auth/setup-complete", func(w http.ResponseWriter, r *http.Request) {
		var request struct{}
		if !ReadJSONRequest(w, r, &request) {
			return
		}
		state, err := s.CompleteSetup(token(r))
		if err != nil {
			respondAuthError(w, err)
			return
		}
		respond(w, http.StatusOK, state)
	})
	mux.HandleFunc("POST /api/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		var request struct{}
		if !ReadJSONRequest(w, r, &request) {
			return
		}
		s.Logout(token(r))
		setCookie(w, r, "")
		respond(w, http.StatusOK, SessionInfo{})
	})
	mux.HandleFunc("PUT /api/auth/profile", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Email       string `json:"email"`
			Description string `json:"description"`
		}
		if !ReadJSONRequest(w, r, &request) {
			return
		}
		state, err := s.UpdateAdminProfile(token(r), request.Email, request.Description)
		if err != nil {
			respondAuthError(w, err)
			return
		}
		respond(w, http.StatusOK, state)
	})
	mux.HandleFunc("GET /api/auth/sessions", func(w http.ResponseWriter, r *http.Request) {
		sessions, err := s.ListSessions(token(r))
		if err != nil {
			respondAuthError(w, err)
			return
		}
		respond(w, http.StatusOK, struct {
			Sessions []ActiveSession `json:"sessions"`
		}{Sessions: sessions})
	})
	mux.HandleFunc("POST /api/auth/logout-others", func(w http.ResponseWriter, r *http.Request) {
		var request struct{}
		if !ReadJSONRequest(w, r, &request) {
			return
		}
		sessions, revoked, err := s.RevokeOtherSessions(token(r))
		if err != nil {
			respondAuthError(w, err)
			return
		}
		respond(w, http.StatusOK, struct {
			Sessions []ActiveSession `json:"sessions"`
			Revoked  int             `json:"revoked"`
		}{Sessions: sessions, Revoked: revoked})
	})
}

func passwordHandler(change func(string, string, string) (SessionInfo, string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			CurrentPassword string `json:"currentPassword"`
			NewPassword     string `json:"newPassword"`
		}
		if !ReadJSONRequest(w, r, &request) {
			return
		}
		state, value, err := change(token(r), request.CurrentPassword, request.NewPassword)
		if err != nil {
			respondAuthError(w, err)
			return
		}
		setCookie(w, r, value)
		respond(w, http.StatusOK, state)
	}
}

func isWizardRoute(path string) bool {
	switch path {
	case "/api/status", "/api/packages", "/api/network", "/api/network/mdns",
		"/api/system/overview", "/api/system/time", "/api/storage":
		return true
	}
	return strings.HasPrefix(path, "/api/auth/") || strings.HasPrefix(path, "/api/storage/")
}

// Protect authorizes all management API paths, including routes added later.
// Only health, session discovery, and the login endpoint are publicly accessible.
func (s *Service) Protect(next http.Handler) http.Handler {
	protected := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			switch r.URL.Path {
			case "/api/health", "/api/auth/session", "/api/auth/login":
			default:
				state := s.Session(token(r))
				if !state.Authenticated {
					respondError(w, http.StatusUnauthorized, "authentication_required")
					return
				}
				s.RecordClientIP(token(r), r.RemoteAddr)
				if state.FileUser && r.URL.Path != "/api/auth/logout" && (r.URL.Path == "/api/files/settings" || (r.URL.Path != "/api/files" && !strings.HasPrefix(r.URL.Path, "/api/files/"))) {
					respondError(w, http.StatusForbidden, "permission_denied")
					return
				}
				if state.MustChangePassword && r.URL.Path != "/api/auth/initial-password" && r.URL.Path != "/api/auth/logout" {
					respondAuthError(w, ErrInitialPasswordRequired)
					return
				}
				if !state.MustChangePassword && r.URL.Path == "/api/auth/initial-password" {
					respondAuthError(w, ErrInitialPasswordCompleted)
					return
				}
				if !state.FileUser && !state.MustChangePassword && !state.SetupCompleted && !isWizardRoute(r.URL.Path) {
					respondAuthError(w, ErrSetupRequired)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
	return http.NewCrossOriginProtection().Handler(protected)
}
