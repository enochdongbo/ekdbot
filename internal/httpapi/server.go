package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"ekdbot/control-plane/internal/auth"
	"ekdbot/control-plane/internal/chat"
	"ekdbot/control-plane/internal/ident"
	"ekdbot/control-plane/internal/task"
)

type requestIDKey struct{}

type Server struct {
	repository        task.Repository
	chatRepository    chat.Repository
	token             string
	agentWorkerToken  string
	speechWorkerToken string
	principal         auth.Principal
	login             *auth.MagicLinkService
	frontend          http.Handler
	secureCookie      bool
	logger            *slog.Logger
}

type Options struct {
	Login             *auth.MagicLinkService
	ChatRepository    chat.Repository
	AgentWorkerToken  string
	SpeechWorkerToken string
	Frontend          http.Handler
	SecureCookie      bool
}

func New(repository task.Repository, token string, principal auth.Principal, logger *slog.Logger) *Server {
	return NewWithOptions(repository, token, principal, logger, Options{})
}

func NewWithOptions(repository task.Repository, token string, principal auth.Principal, logger *slog.Logger, options Options) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		repository:        repository,
		chatRepository:    options.ChatRepository,
		token:             token,
		agentWorkerToken:  options.AgentWorkerToken,
		speechWorkerToken: options.SpeechWorkerToken,
		principal:         principal,
		login:             options.Login,
		frontend:          options.Frontend,
		secureCookie:      options.SecureCookie,
		logger:            logger,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.health)
	mux.HandleFunc("/v1/auth/magic-links", s.magicLinkRequest)
	mux.HandleFunc("/v1/auth/verify", s.verifyMagicLink)
	mux.HandleFunc("/v1/auth/session", s.currentSession)
	mux.HandleFunc("/v1/auth/logout", s.logout)
	mux.Handle("/v1/tasks", s.requireBearer(http.HandlerFunc(s.tasks)))
	mux.Handle("/v1/tasks/", s.requireBearer(http.HandlerFunc(s.taskByID)))
	mux.Handle("/v1/chat/messages", s.requireBearer(http.HandlerFunc(s.createChatMessage)))
	mux.Handle("/v1/chat/conversations", s.requireBearer(http.HandlerFunc(s.chatConversations)))
	mux.Handle("/v1/chat/conversations/", s.requireBearer(http.HandlerFunc(s.chatConversation)))
	mux.HandleFunc("/v1/worker/", s.workerOperations)
	if s.frontend != nil {
		mux.Handle("/", s.frontend)
	} else {
		mux.HandleFunc("/", s.notFound)
	}
	return s.withRequestID(mux)
}

func (s *Server) withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID, err := ident.NewUUID()
		if err != nil {
			s.logger.Error("could not generate request ID")
			writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable", "The request could not be processed.", "")
			return
		}
		w.Header().Set("X-Request-ID", requestID)
		ctx := context.WithValue(r.Context(), requestIDKey{}, requestID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) requireBearer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.token != "" && auth.ValidateBearer(r.Header.Get("Authorization"), s.token) {
			ctx := auth.WithPrincipal(r.Context(), s.principal)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		if s.login != nil {
			if cookie, err := r.Cookie(auth.SessionCookieName); err == nil && cookie.Value != "" {
				_, valid, lookupErr := s.login.LookupSession(r.Context(), cookie.Value)
				if lookupErr != nil {
					s.logger.Error("session lookup failed", "request_id", requestIDFromContext(r.Context()), "error", lookupErr)
					writeProblem(w, r, http.StatusInternalServerError, "Internal Server Error", "The request could not be completed.", requestIDFromContext(r.Context()))
					return
				}
				if valid {
					ctx := auth.WithPrincipal(r.Context(), s.principal)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid session or bearer token is required.", requestIDFromContext(r.Context()))
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, r, http.MethodGet)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.repository.Ping(ctx); err != nil {
		s.logger.Error("readiness check failed", "request_id", requestIDFromContext(r.Context()), "error", err)
		writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable", "The service is not ready.", requestIDFromContext(r.Context()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) tasks(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		s.createTask(w, r)
	case http.MethodGet:
		s.listTasks(w, r)
	default:
		methodNotAllowed(w, r, http.MethodGet+", "+http.MethodPost)
	}
}

func (s *Server) taskByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, r, http.MethodGet)
		return
	}
	id := r.URL.Path[len("/v1/tasks/"):]
	if !ident.IsUUID(id) {
		writeProblem(w, r, http.StatusBadRequest, "Bad Request", "The task ID must be a UUID.", requestIDFromContext(r.Context()))
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid session or bearer token is required.", requestIDFromContext(r.Context()))
		return
	}
	item, err := s.repository.Get(r.Context(), principal.TenantID, id)
	if errors.Is(err, task.ErrNotFound) {
		writeProblem(w, r, http.StatusNotFound, "Not Found", "The task does not exist.", requestIDFromContext(r.Context()))
		return
	}
	if err != nil {
		s.storageError(w, r, "get_task", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]task.Task{"task": item})
}

func requestIDFromContext(ctx context.Context) string {
	requestID, _ := ctx.Value(requestIDKey{}).(string)
	return requestID
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request, allowed string) {
	w.Header().Set("Allow", allowed)
	writeProblem(w, r, http.StatusMethodNotAllowed, "Method Not Allowed", "This method is not supported for the resource.", requestIDFromContext(r.Context()))
}

func parseLimit(raw string) (int, error) {
	if raw == "" {
		return 25, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 || value > 100 {
		return 0, errors.New("limit must be an integer from 1 to 100")
	}
	return value, nil
}
