package api

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/apns"
)

const (
	deviceTokenMinLen = 64
	deviceTokenMaxLen = 200
	maxDevicesPerUser = 20
	pushBatchTimeout  = 3 * time.Second
)

// normalizeDeviceToken validates that raw is an even-length hexadecimal string of 64 to 200 characters
// and returns its lowercase form.
func normalizeDeviceToken(raw string) (string, bool) {
	if len(raw) < deviceTokenMinLen || len(raw) > deviceTokenMaxLen || len(raw)%2 != 0 {
		return "", false
	}
	for i := range len(raw) {
		c := raw[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return "", false
		}
	}
	return strings.ToLower(raw), true
}

// putDevice registers or updates an APNs device token for the signed-in user.
func (s *Server) putDevice(w http.ResponseWriter, r *http.Request) {
	sub := caller(r).userID
	token, ok := normalizeDeviceToken(r.PathValue("token"))
	if !ok {
		writeJSON(w, http.StatusBadRequest, Error{Message: "token must be 64 to 200 hexadecimal characters"})
		return
	}
	rawBody, ok := readRequestBody(w, r)
	if !ok {
		return
	}
	env := Production
	if len(bytes.TrimSpace(rawBody)) > 0 {
		var body DeviceRegistration
		if err := json.Unmarshal(rawBody, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, Error{Message: "invalid JSON body"})
			return
		}
		if body.Environment != nil {
			if !body.Environment.Valid() {
				writeJSON(w, http.StatusBadRequest, Error{Message: "environment must be production or sandbox"})
				return
			}
			env = *body.Environment
		}
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			"INSERT INTO devices (token, user_id, environment, updated_at) VALUES ($1, $2, $3, now()) "+
				"ON CONFLICT (token) DO UPDATE SET user_id = EXCLUDED.user_id, environment = EXCLUDED.environment, updated_at = now()",
			token, sub, string(env)); err != nil {
			return err
		}
		rows, err := tx.Query(ctx,
			"SELECT token FROM devices WHERE user_id = $1 ORDER BY updated_at DESC, token ASC OFFSET $2",
			sub, maxDevicesPerUser)
		if err != nil {
			return err
		}
		stale, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(stale) > 0 {
			if _, err := tx.Exec(ctx, "DELETE FROM devices WHERE token = ANY($1::text[])", stale); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		serverError(w, r, sub, err)
		return
	}
	writeNoContent(w)
}

// deleteDevice removes an APNs device token owned by the signed-in user.
func (s *Server) deleteDevice(w http.ResponseWriter, r *http.Request) {
	sub := caller(r).userID
	token, ok := normalizeDeviceToken(r.PathValue("token"))
	if !ok {
		writeJSON(w, http.StatusBadRequest, Error{Message: "token must be 64 to 200 hexadecimal characters"})
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "DELETE FROM devices WHERE user_id = $1 AND token = $2", sub, token)
		return err
	})
	if err != nil {
		serverError(w, r, sub, err)
		return
	}
	writeNoContent(w)
}

type deviceTarget struct {
	token   string
	sandbox bool
}

// notifyRace sends APNs push notifications for a race lifecycle event and removes tokens rejected with HTTP 410.
// Delivery failures are logged and never fail the caller's HTTP response.
func (s *Server) notifyRace(ctx context.Context, groupID, raceID, actorID, actorName, event string, target int) {
	if s.Push == nil {
		return
	}
	if strings.TrimSpace(actorName) == "" {
		actorName = "Ktoś z grupy"
	}
	var (
		title string
		body  string
		rows  pgx.Rows
		err   error
	)
	switch event {
	case "started":
		title = "Nowe zawody"
		body = fmt.Sprintf("%s rozpoczyna zawody do %d pkt. Dołącz!", actorName, target)
		rows, err = s.DB.Query(ctx,
			"SELECT d.token, d.environment FROM devices d JOIN users u ON u.id = d.user_id WHERE u.group_id = $1 AND u.id <> $2",
			groupID, actorID)
	case "joined":
		title = "Zawody"
		body = fmt.Sprintf("%s dołącza do zawodów.", actorName)
		rows, err = s.DB.Query(ctx,
			"SELECT d.token, d.environment FROM devices d JOIN race_participants rp ON rp.user_id = d.user_id WHERE rp.race_id = $1 AND rp.user_id IS NOT NULL AND rp.user_id <> $2",
			raceID, actorID)
	case "finished":
		title = "Koniec zawodów"
		body = fmt.Sprintf("%s wygrywa zawody!", actorName)
		rows, err = s.DB.Query(ctx,
			"SELECT d.token, d.environment FROM devices d JOIN race_participants rp ON rp.user_id = d.user_id WHERE rp.race_id = $1 AND rp.user_id IS NOT NULL AND rp.user_id <> $2",
			raceID, actorID)
	case "cancelled":
		title = "Koniec zawodów"
		body = fmt.Sprintf("%s anuluje zawody.", actorName)
		rows, err = s.DB.Query(ctx,
			"SELECT d.token, d.environment FROM devices d JOIN race_participants rp ON rp.user_id = d.user_id WHERE rp.race_id = $1 AND rp.user_id IS NOT NULL AND rp.user_id <> $2",
			raceID, actorID)
	default:
		return
	}
	if err != nil {
		slog.ErrorContext(ctx, "race push device lookup failed", "raceId", raceID, "event", event, "error", err)
		return
	}
	targets, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (deviceTarget, error) {
		var tok, env string
		if err := row.Scan(&tok, &env); err != nil {
			return deviceTarget{}, err
		}
		return deviceTarget{token: tok, sandbox: env == string(Sandbox)}, nil
	})
	if err != nil {
		slog.ErrorContext(ctx, "race push device scan failed", "raceId", raceID, "event", event, "error", err)
		return
	}
	if len(targets) == 0 {
		return
	}
	pushCtx, cancel := context.WithTimeout(ctx, pushBatchTimeout)
	defer cancel()

	var (
		mu           sync.Mutex
		unregistered []string
		wg           sync.WaitGroup
	)
	for _, t := range targets {
		wg.Go(func() {
			err := s.Push(pushCtx, apns.Notification{
				Token:   t.token,
				Sandbox: t.sandbox,
				Title:   title,
				Body:    body,
				RaceID:  raceID,
				Event:   event,
			})
			if err == nil {
				return
			}
			if errors.Is(err, apns.ErrUnregistered) {
				mu.Lock()
				unregistered = append(unregistered, t.token)
				mu.Unlock()
				return
			}
			slog.ErrorContext(ctx, "race push failed", "raceId", raceID, "event", event, "error", err)
		})
	}
	wg.Wait()

	if len(unregistered) == 0 {
		return
	}
	if _, err := s.DB.Exec(ctx, "DELETE FROM devices WHERE token = ANY($1::text[])", unregistered); err != nil {
		slog.ErrorContext(ctx, "race push unregistered token cleanup failed", "count", len(unregistered), "error", err)
	}
}
