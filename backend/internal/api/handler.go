package api

//go:generate go tool oapi-codegen -config oapi-codegen.yaml ../../../api/openapi.yaml

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/apns"
)

const maxRequestBodyBytes = 64 << 10

// Server serves the HTTP API routes.
type Server struct {
	DB *pgxpool.Pool
	// AI calls the AI model. An error means that the model gave no answer: an *AIError is an answer of the API with a
	// status outside 2xx.
	AI func(ctx context.Context, req AIRequest) (AIResponse, error)
	// AIModel overrides DefaultAIModel when non-empty.
	AIModel string
	// Push sends an APNs notification. When nil, push notifications are skipped.
	Push func(ctx context.Context, n apns.Notification) error
	// Now overrides the current clock in tests. When nil, time.Now is used.
	Now func() time.Time

	limitOnce sync.Once
	limiter   *rateLimiter

	aiInitOnce sync.Once
	aiLimiter  *rateLimiter
	aiSem      chan struct{}
}

func (s *Server) aiModel() string {
	return cmp.Or(s.AIModel, DefaultAIModel)
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Handler returns the HTTP handler for all API routes with security response headers.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/auth/login", s.rateLimit(s.login))
	mux.HandleFunc("POST /v1/auth/refresh", s.rateLimit(s.refreshTokens))
	mux.HandleFunc("POST /v1/auth/logout", s.logout)
	mux.HandleFunc("POST /v1/auth/password", s.rateLimit(s.requireAuth(s.changePassword)))

	mux.HandleFunc("GET /v1/me", s.requireAuth(s.getMe))
	mux.HandleFunc("PATCH /v1/me", s.requireAuth(s.patchMe))
	mux.HandleFunc("DELETE /v1/me", s.requireAuth(s.deleteMe))
	mux.HandleFunc("PUT /v1/me/ai-consent", s.requireAuth(s.putConsent))
	mux.HandleFunc("DELETE /v1/me/ai-consent", s.requireAuth(s.deleteConsent))
	mux.HandleFunc("PUT /v1/me/devices/{token}", s.requireAuth(s.putDevice))
	mux.HandleFunc("DELETE /v1/me/devices/{token}", s.requireAuth(s.deleteDevice))

	mux.HandleFunc("POST /v1/groups", s.requireAuth(s.createGroup))
	mux.HandleFunc("GET /v1/groups/{groupId}", s.requireAuth(s.getGroup))
	mux.HandleFunc("PATCH /v1/groups/{groupId}", s.requireAuth(s.patchGroup))
	mux.HandleFunc("GET /v1/groups/{groupId}/members", s.requireAuth(s.listMembers))
	mux.HandleFunc("DELETE /v1/groups/{groupId}/members/{userId}", s.requireAuth(s.removeMember))

	mux.HandleFunc("POST /v1/groups/{groupId}/cards", s.requireAuth(s.createCard))
	mux.HandleFunc("GET /v1/groups/{groupId}/cards", s.requireAuth(s.listCards))
	mux.HandleFunc("PATCH /v1/groups/{groupId}/cards/{cardId}", s.requireAuth(s.patchCard))
	mux.HandleFunc("DELETE /v1/groups/{groupId}/cards/{cardId}", s.requireAuth(s.archiveCard))
	mux.HandleFunc("GET /v1/groups/{groupId}/study", s.requireAuth(s.getStudyQueue))
	mux.HandleFunc("POST /v1/groups/{groupId}/reviews", s.requireAuth(s.createReview))
	mux.HandleFunc("POST /v1/groups/{groupId}/drafts", s.requireAuth(s.createDraft))
	mux.HandleFunc("POST /v1/groups/{groupId}/grammar-checks", s.requireAuth(s.createGrammarCheck))

	mux.HandleFunc("POST /v1/groups/{groupId}/races", s.requireAuth(s.startRace))
	mux.HandleFunc("GET /v1/groups/{groupId}/races", s.requireAuth(s.listRaces))
	mux.HandleFunc("GET /v1/groups/{groupId}/races/current", s.requireAuth(s.getCurrentRace))
	mux.HandleFunc("DELETE /v1/groups/{groupId}/races/{raceId}", s.requireAuth(s.cancelRace))
	mux.HandleFunc("POST /v1/groups/{groupId}/races/{raceId}/participants", s.requireAuth(s.joinRace))
	mux.HandleFunc("GET /v1/groups/{groupId}/races/{raceId}/study", s.requireAuth(s.getRaceStudyQueue))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, Error{Message: "not found"})
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) getMe(w http.ResponseWriter, r *http.Request) {
	me := caller(r).me
	if me.Id == "" {
		writeJSON(w, http.StatusUnauthorized, Error{Message: "unauthorized"})
		return
	}
	writeJSON(w, http.StatusOK, me)
}

// serverError logs the cause and answers 500 with a fixed message.
func serverError(w http.ResponseWriter, r *http.Request, sub string, err error) {
	slog.ErrorContext(r.Context(), r.Pattern, "sub", sub, "error", err)
	writeJSON(w, http.StatusInternalServerError, Error{Message: "internal error"})
}

func readUser(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, sub string) (Me, bool, error) {
	subID, ok := parseUUID(sub)
	if !ok {
		return Me{}, false, nil
	}
	var me Me
	err := q.QueryRow(ctx, "SELECT id, email, display_name, direction, COALESCE(reminder, false), ai_consent_at, group_id FROM users WHERE id = $1", subID).
		Scan(&me.Id, &me.Email, &me.DisplayName, &me.Direction, &me.Reminder, &me.AiConsentAt, &me.GroupId)
	if errors.Is(err, pgx.ErrNoRows) {
		return Me{}, false, nil
	}
	return me, err == nil, err
}

func readRequestBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if r.Body == nil {
		return nil, true
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		writeJSON(w, http.StatusRequestEntityTooLarge, Error{Message: "request body too large"})
		return nil, false
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, Error{Message: "invalid JSON body"})
		return nil, false
	}
	return body, true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	body, ok := readRequestBody(w, r)
	if !ok {
		return false
	}
	if err := json.Unmarshal(body, dst); err != nil {
		writeJSON(w, http.StatusBadRequest, Error{Message: "invalid JSON body"})
		return false
	}
	return true
}

// writeJSON marshals v as JSON; the generated contract types always marshal.
func writeJSON(w http.ResponseWriter, status int, v any) {
	body, _ := json.Marshal(v)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeNoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

// parseUUID parses s as a PostgreSQL UUID.
func parseUUID(s string) (pgtype.UUID, bool) {
	var id pgtype.UUID
	return id, id.Scan(s) == nil
}
