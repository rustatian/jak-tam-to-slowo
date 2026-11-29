package api

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
)

const (
	raceTargetMin      = 1
	raceTargetMax      = 100
	raceListDefault    = 20
	raceListMax        = 100
	deletedAccountName = "Usunięte konto"
	raceColumns        = "id, direction, target, status, created_by, winner_id, created_at, started_at, finished_at, version"
)

var (
	errOpenRaceExists = errors.New("a race is already open")
	errRaceNotFound   = errors.New("race not found")
	errRaceNotOpen    = errors.New("race is not open")
	errNotParticipant = errors.New("only a participant can cancel the race")
)

// raceKey is the cursor of a past race in listRaces.
type raceKey struct {
	FinishedAt time.Time `json:"finishedAt"`
	ID         string    `json:"id"`
}

func scanRace(row pgx.Row) (Race, error) {
	var r Race
	err := row.Scan(&r.Id, &r.Direction, &r.Target, &r.Status, &r.CreatedBy, &r.WinnerId, &r.CreatedAt, &r.StartedAt, &r.FinishedAt, &r.Version)
	return r, err
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// loadRaceParticipants returns the participants of each race ID, ordered by score descending, join time ascending, then ID.
func loadRaceParticipants(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, raceIDs []string) (map[string][]RaceParticipant, error) {
	byRace := make(map[string][]RaceParticipant, len(raceIDs))
	for _, id := range raceIDs {
		byRace[id] = []RaceParticipant{}
	}
	if len(raceIDs) == 0 {
		return byRace, nil
	}
	rows, err := q.Query(ctx,
		"SELECT rp.race_id, rp.id, rp.user_id, "+
			"CASE WHEN rp.user_id IS NULL THEN $2 ELSE COALESCE(u.display_name, $2) END, "+
			"rp.score, rp.joined_at "+
			"FROM race_participants rp "+
			"LEFT JOIN users u ON u.id = rp.user_id "+
			"WHERE rp.race_id = ANY($1::uuid[]) "+
			"ORDER BY rp.score DESC, rp.joined_at ASC, rp.id ASC",
		raceIDs, deletedAccountName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raceID string
		var p RaceParticipant
		if err := rows.Scan(&raceID, &p.Id, &p.UserId, &p.DisplayName, &p.Score, &p.JoinedAt); err != nil {
			return nil, err
		}
		byRace[raceID] = append(byRace[raceID], p)
	}
	return byRace, rows.Err()
}

// startRace starts an open race in the group and joins the caller with score 0.
func (s *Server) startRace(ctx context.Context, req events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	me, fail := s.member(ctx, req)
	if fail != nil {
		return *fail
	}
	var body RaceCreate
	if err := json.Unmarshal([]byte(req.Body), &body); err != nil {
		return jsonResponse(http.StatusBadRequest, Error{Message: "invalid JSON body"})
	}
	switch {
	case !body.Direction.Valid():
		return jsonResponse(http.StatusBadRequest, Error{Message: "direction must be ru-pl or pl-ru"})
	case body.Target < raceTargetMin || body.Target > raceTargetMax:
		return jsonResponse(http.StatusBadRequest, Error{Message: "target must be a whole number from 1 to 100"})
	}
	groupID := req.PathParameters["groupId"]
	var race Race
	err := db.Tx(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		race, err = scanRace(tx.QueryRow(ctx,
			"INSERT INTO races (group_id, open_group_id, direction, target, created_by) "+
				"VALUES ($1, $1, $2, $3, $4) RETURNING "+raceColumns,
			groupID, body.Direction, body.Target, me.Id))
		if isUniqueViolation(err) {
			return errOpenRaceExists
		}
		if err != nil {
			return err
		}
		var p RaceParticipant
		p.DisplayName = me.DisplayName
		if err := tx.QueryRow(ctx,
			"INSERT INTO race_participants (race_id, user_id) VALUES ($1, $2) RETURNING id, user_id, score, joined_at",
			race.Id, me.Id).Scan(&p.Id, &p.UserId, &p.Score, &p.JoinedAt); err != nil {
			return err
		}
		race.Participants = []RaceParticipant{p}
		return nil
	})
	if errors.Is(err, errOpenRaceExists) {
		return jsonResponse(http.StatusConflict, Error{Message: "a race is already open"})
	}
	if err != nil {
		return serverError(ctx, req, me.Id, err)
	}
	return jsonResponse(http.StatusCreated, race)
}

// getCurrentRace returns the open race of the group, or 204 when no race is open.
func (s *Server) getCurrentRace(ctx context.Context, req events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	me, fail := s.member(ctx, req)
	if fail != nil {
		return *fail
	}
	race, err := scanRace(s.DB.QueryRow(ctx,
		"SELECT "+raceColumns+" FROM races WHERE open_group_id = $1",
		req.PathParameters["groupId"]))
	if errors.Is(err, pgx.ErrNoRows) {
		return noContent()
	}
	if err != nil {
		return serverError(ctx, req, me.Id, err)
	}
	byRace, err := loadRaceParticipants(ctx, s.DB, []string{race.Id})
	if err != nil {
		return serverError(ctx, req, me.Id, err)
	}
	race.Participants = byRace[race.Id]
	return jsonResponse(http.StatusOK, race)
}

// listRaces lists past (finished or cancelled) races of the group, newest finished first.
func (s *Server) listRaces(ctx context.Context, req events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	me, fail := s.member(ctx, req)
	if fail != nil {
		return *fail
	}
	query, err := url.ParseQuery(req.RawQueryString)
	if err != nil {
		return jsonResponse(http.StatusBadRequest, Error{Message: "invalid query string"})
	}
	limit := raceListDefault
	if query.Has("limit") {
		limit, err = strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 1 || limit > raceListMax {
			return jsonResponse(http.StatusBadRequest, Error{Message: "limit must be a whole number from 1 to 100"})
		}
	}
	var afterTime *time.Time
	var afterID pgtype.UUID
	if query.Has("after") {
		var key raceKey
		b, err := base64.RawURLEncoding.DecodeString(query.Get("after"))
		if err != nil || json.Unmarshal(b, &key) != nil || key.FinishedAt.IsZero() {
			return jsonResponse(http.StatusBadRequest, Error{Message: "invalid after"})
		}
		var ok bool
		afterID, ok = parseUUID(key.ID)
		if !ok {
			return jsonResponse(http.StatusBadRequest, Error{Message: "invalid after"})
		}
		afterTime = &key.FinishedAt
	}
	groupID := req.PathParameters["groupId"]
	var rows pgx.Rows
	if afterTime == nil {
		rows, err = s.DB.Query(ctx,
			"SELECT "+raceColumns+" FROM races WHERE group_id = $1 AND status <> 'open' "+
				"ORDER BY finished_at DESC, id DESC LIMIT $2",
			groupID, limit+1)
	} else {
		rows, err = s.DB.Query(ctx,
			"SELECT "+raceColumns+" FROM races WHERE group_id = $1 AND status <> 'open' "+
				"AND (finished_at < $2 OR (finished_at = $2 AND id < $3)) "+
				"ORDER BY finished_at DESC, id DESC LIMIT $4",
			groupID, *afterTime, afterID, limit+1)
	}
	if err != nil {
		return serverError(ctx, req, me.Id, err)
	}
	races, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Race, error) { return scanRace(row) })
	if err != nil {
		return serverError(ctx, req, me.Id, err)
	}
	var next *string
	if len(races) > limit {
		races = races[:limit]
		last := races[limit-1]
		b, _ := json.Marshal(raceKey{FinishedAt: *last.FinishedAt, ID: last.Id})
		s := base64.RawURLEncoding.EncodeToString(b)
		next = &s
	}
	if races == nil {
		races = []Race{}
	}
	ids := make([]string, len(races))
	for i, r := range races {
		ids[i] = r.Id
	}
	byRace, err := loadRaceParticipants(ctx, s.DB, ids)
	if err != nil {
		return serverError(ctx, req, me.Id, err)
	}
	for i := range races {
		races[i].Participants = byRace[races[i].Id]
	}
	return jsonResponse(http.StatusOK, Races{Races: races, Next: next})
}

// joinRace adds the signed-in group member to an open race. Repeat joins return 200 without changing the race.
func (s *Server) joinRace(ctx context.Context, req events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	me, fail := s.member(ctx, req)
	if fail != nil {
		return *fail
	}
	raceID, ok := parseUUID(req.PathParameters["raceId"])
	if !ok {
		return jsonResponse(http.StatusNotFound, Error{Message: "race not found"})
	}
	groupID := req.PathParameters["groupId"]
	var race Race
	var status int
	err := db.Tx(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		race, err = scanRace(tx.QueryRow(ctx,
			"SELECT "+raceColumns+" FROM races WHERE group_id = $1 AND id = $2",
			groupID, raceID))
		if errors.Is(err, pgx.ErrNoRows) {
			return errRaceNotFound
		}
		if err != nil {
			return err
		}
		if race.Status != Open {
			return errRaceNotOpen
		}
		tag, err := tx.Exec(ctx,
			"INSERT INTO race_participants (race_id, user_id) VALUES ($1, $2) ON CONFLICT (race_id, user_id) DO NOTHING",
			raceID, me.Id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			status = http.StatusOK
		} else {
			// Updating the race row bumps version, sets started_at on the second participant, and creates a write
			// conflict with a concurrent cancel or finish on Aurora DSQL.
			race, err = scanRace(tx.QueryRow(ctx,
				"UPDATE races SET started_at = CASE WHEN (SELECT COUNT(*) FROM race_participants WHERE race_id = $2) >= 2 "+
					"THEN COALESCE(started_at, now()) ELSE started_at END, version = version + 1 "+
					"WHERE group_id = $1 AND id = $2 AND status = 'open' RETURNING "+raceColumns,
				groupID, raceID))
			if errors.Is(err, pgx.ErrNoRows) {
				return errRaceNotOpen
			}
			if err != nil {
				return err
			}
			status = http.StatusCreated
		}
		byRace, err := loadRaceParticipants(ctx, tx, []string{race.Id})
		if err != nil {
			return err
		}
		race.Participants = byRace[race.Id]
		return nil
	})
	switch {
	case errors.Is(err, errRaceNotFound):
		return jsonResponse(http.StatusNotFound, Error{Message: "race not found"})
	case errors.Is(err, errRaceNotOpen):
		return jsonResponse(http.StatusConflict, Error{Message: "race is not open"})
	case err != nil:
		return serverError(ctx, req, me.Id, err)
	}
	return jsonResponse(status, race)
}

// cancelRace cancels an open race. Only a participant of the race can cancel it.
func (s *Server) cancelRace(ctx context.Context, req events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	me, fail := s.member(ctx, req)
	if fail != nil {
		return *fail
	}
	raceID, ok := parseUUID(req.PathParameters["raceId"])
	if !ok {
		return jsonResponse(http.StatusNotFound, Error{Message: "race not found"})
	}
	groupID := req.PathParameters["groupId"]
	err := db.Tx(ctx, s.DB, func(tx pgx.Tx) error {
		var status RaceStatus
		err := tx.QueryRow(ctx,
			"SELECT status FROM races WHERE group_id = $1 AND id = $2",
			groupID, raceID).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return errRaceNotFound
		}
		if err != nil {
			return err
		}
		var participant bool
		if err := tx.QueryRow(ctx,
			"SELECT EXISTS (SELECT 1 FROM race_participants WHERE race_id = $1 AND user_id = $2)",
			raceID, me.Id).Scan(&participant); err != nil {
			return err
		}
		if !participant {
			return errNotParticipant
		}
		if status != Open {
			return errRaceNotOpen
		}
		tag, err := tx.Exec(ctx,
			"UPDATE races SET status = 'cancelled', open_group_id = NULL, finished_at = now(), version = version + 1 "+
				"WHERE group_id = $1 AND id = $2 AND status = 'open'",
			groupID, raceID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errRaceNotOpen
		}
		return nil
	})
	switch {
	case errors.Is(err, errRaceNotFound):
		return jsonResponse(http.StatusNotFound, Error{Message: "race not found"})
	case errors.Is(err, errNotParticipant):
		return jsonResponse(http.StatusForbidden, Error{Message: "only a participant can cancel the race"})
	case errors.Is(err, errRaceNotOpen):
		return jsonResponse(http.StatusConflict, Error{Message: "race is not open"})
	case err != nil:
		return serverError(ctx, req, me.Id, err)
	}
	return noContent()
}
