package api

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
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
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && pgErr.Code == "23505"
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
func (s *Server) startRace(w http.ResponseWriter, r *http.Request) {
	me, ok := s.member(w, r)
	if !ok {
		return
	}
	var body RaceCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	switch {
	case !body.Direction.Valid():
		writeJSON(w, http.StatusBadRequest, Error{Message: "direction must be ru-pl or pl-ru"})
		return
	case body.Target < raceTargetMin || body.Target > raceTargetMax:
		writeJSON(w, http.StatusBadRequest, Error{Message: "target must be a whole number from 1 to 100"})
		return
	}
	ctx := r.Context()
	groupID := r.PathValue("groupId")
	var race Race
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		race, err = scanRace(tx.QueryRow(ctx,
			"INSERT INTO races (group_id, direction, target, created_by) "+
				"VALUES ($1, $2, $3, $4) RETURNING "+raceColumns,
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
		writeJSON(w, http.StatusConflict, Error{Message: "a race is already open"})
		return
	}
	if err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	s.notifyRace(ctx, groupID, race.Id, me.Id, me.DisplayName, "started", race.Target)
	writeJSON(w, http.StatusCreated, race)
}

// getCurrentRace returns the open race of the group, or 204 when no race is open.
func (s *Server) getCurrentRace(w http.ResponseWriter, r *http.Request) {
	me, ok := s.member(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	race, err := scanRace(s.DB.QueryRow(ctx,
		"SELECT "+raceColumns+" FROM races WHERE group_id = $1 AND status = 'open'",
		r.PathValue("groupId")))
	if errors.Is(err, pgx.ErrNoRows) {
		writeNoContent(w)
		return
	}
	if err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	byRace, err := loadRaceParticipants(ctx, s.DB, []string{race.Id})
	if err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	race.Participants = byRace[race.Id]
	writeJSON(w, http.StatusOK, race)
}

// listRaces lists past (finished or cancelled) races of the group, newest finished first.
func (s *Server) listRaces(w http.ResponseWriter, r *http.Request) {
	me, ok := s.member(w, r)
	if !ok {
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, Error{Message: "invalid query string"})
		return
	}
	limit := raceListDefault
	if query.Has("limit") {
		limit, err = strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 1 || limit > raceListMax {
			writeJSON(w, http.StatusBadRequest, Error{Message: "limit must be a whole number from 1 to 100"})
			return
		}
	}
	var afterTime *time.Time
	var afterID pgtype.UUID
	if query.Has("after") {
		var key raceKey
		b, err := base64.RawURLEncoding.DecodeString(query.Get("after"))
		if err != nil || json.Unmarshal(b, &key) != nil || key.FinishedAt.IsZero() {
			writeJSON(w, http.StatusBadRequest, Error{Message: "invalid after"})
			return
		}
		var ok bool
		afterID, ok = parseUUID(key.ID)
		if !ok {
			writeJSON(w, http.StatusBadRequest, Error{Message: "invalid after"})
			return
		}
		afterTime = &key.FinishedAt
	}
	ctx := r.Context()
	groupID := r.PathValue("groupId")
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
		serverError(w, r, me.Id, err)
		return
	}
	races, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Race, error) { return scanRace(row) })
	if err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	var next *string
	if len(races) > limit {
		races = races[:limit]
		last := races[limit-1]
		b, _ := json.Marshal(raceKey{FinishedAt: *last.FinishedAt, ID: last.Id})
		next = new(base64.RawURLEncoding.EncodeToString(b))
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
		serverError(w, r, me.Id, err)
		return
	}
	for i := range races {
		races[i].Participants = byRace[races[i].Id]
	}
	writeJSON(w, http.StatusOK, Races{Races: races, Next: next})
}

// joinRace adds the signed-in group member to an open race. Repeat joins return 200 without changing the race.
func (s *Server) joinRace(w http.ResponseWriter, r *http.Request) {
	me, ok := s.member(w, r)
	if !ok {
		return
	}
	raceID, ok := parseUUID(r.PathValue("raceId"))
	if !ok {
		writeJSON(w, http.StatusNotFound, Error{Message: "race not found"})
		return
	}
	ctx := r.Context()
	groupID := r.PathValue("groupId")
	var race Race
	var status int
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		race, err = scanRace(tx.QueryRow(ctx,
			"SELECT "+raceColumns+" FROM races WHERE group_id = $1 AND id = $2 FOR NO KEY UPDATE",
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
			// Updating the race row bumps version and sets started_at on the second participant.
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
		writeJSON(w, http.StatusNotFound, Error{Message: "race not found"})
		return
	case errors.Is(err, errRaceNotOpen):
		writeJSON(w, http.StatusConflict, Error{Message: "race is not open"})
		return
	case err != nil:
		serverError(w, r, me.Id, err)
		return
	}
	if status == http.StatusCreated {
		s.notifyRace(ctx, groupID, race.Id, me.Id, me.DisplayName, "joined", race.Target)
	}
	writeJSON(w, status, race)
}

// cancelRace cancels an open race. Only a participant of the race can cancel it.
func (s *Server) cancelRace(w http.ResponseWriter, r *http.Request) {
	me, ok := s.member(w, r)
	if !ok {
		return
	}
	raceID, ok := parseUUID(r.PathValue("raceId"))
	if !ok {
		writeJSON(w, http.StatusNotFound, Error{Message: "race not found"})
		return
	}
	ctx := r.Context()
	groupID := r.PathValue("groupId")
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var status RaceStatus
		err := tx.QueryRow(ctx,
			"SELECT status FROM races WHERE group_id = $1 AND id = $2 FOR NO KEY UPDATE",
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
			"UPDATE races SET status = 'cancelled', finished_at = now(), version = version + 1 "+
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
		writeJSON(w, http.StatusNotFound, Error{Message: "race not found"})
		return
	case errors.Is(err, errNotParticipant):
		writeJSON(w, http.StatusForbidden, Error{Message: "only a participant can cancel the race"})
		return
	case errors.Is(err, errRaceNotOpen):
		writeJSON(w, http.StatusConflict, Error{Message: "race is not open"})
		return
	case err != nil:
		serverError(w, r, me.Id, err)
		return
	}
	s.notifyRace(ctx, groupID, raceID.String(), me.Id, me.DisplayName, "cancelled", 0)
	writeNoContent(w)
}

// raceStudyQueue sorts all non-archived translation cards of a group for training in a race:
// fewest prior answers by the learner in this race first, then highest miss weight (incorrect+1)/(correct+1).
func raceStudyQueue(dir Direction, rows []studyRow, seen map[string]int) RaceStudyQueue {
	slices.SortFunc(rows, func(a, b studyRow) int {
		wa := (a.progress.incorrect + 1) * (b.progress.correct + 1)
		wb := (b.progress.incorrect + 1) * (a.progress.correct + 1)
		return cmp.Or(
			cmp.Compare(seen[a.card.Id], seen[b.card.Id]),
			cmp.Compare(wb, wa),
			cmp.Compare(b.progress.incorrect, a.progress.incorrect),
			a.createdAt.Compare(b.createdAt),
			cmp.Compare(a.card.Id, b.card.Id),
		)
	})
	n := min(len(rows), 10)
	cards := make([]StudyCard, 0, n)
	for _, r := range rows[:n] {
		cards = append(cards, StudyCard{
			Card:            r.card,
			ProgressVersion: r.progress.version,
			Correct:         r.progress.correct,
			Incorrect:       r.progress.incorrect,
		})
	}
	return RaceStudyQueue{Direction: dir, Cards: cards, Total: len(rows)}
}

// getRaceStudyQueue returns up to 10 translation cards for training in an open race.
func (s *Server) getRaceStudyQueue(w http.ResponseWriter, r *http.Request) {
	me, ok := s.member(w, r)
	if !ok {
		return
	}
	raceID, ok := parseUUID(r.PathValue("raceId"))
	if !ok {
		writeJSON(w, http.StatusNotFound, Error{Message: "race not found"})
		return
	}
	ctx := r.Context()
	groupID := r.PathValue("groupId")
	var dir Direction
	var status RaceStatus
	err := s.DB.QueryRow(ctx,
		"SELECT direction, status FROM races WHERE group_id = $1 AND id = $2",
		groupID, raceID).Scan(&dir, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, Error{Message: "race not found"})
		return
	}
	if err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	var participant bool
	if err := s.DB.QueryRow(ctx,
		"SELECT EXISTS (SELECT 1 FROM race_participants WHERE race_id = $1 AND user_id = $2)",
		raceID, me.Id).Scan(&participant); err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	if !participant {
		writeJSON(w, http.StatusForbidden, Error{Message: "not a participant of this race"})
		return
	}
	if status != Open {
		writeJSON(w, http.StatusConflict, Error{Message: "race is not open"})
		return
	}
	rows, err := s.DB.Query(ctx,
		"SELECT "+cardColumns+", created_at, COALESCE(correct, 0), COALESCE(incorrect, 0), last_correct_at, last_incorrect_at, COALESCE(version, 0) "+
			"FROM cards LEFT JOIN card_progress ON card_progress.card_id = cards.id AND card_progress.user_id = $2 "+
			"WHERE group_id = $1 AND kind = 'translation' AND NOT archived",
		groupID, me.Id)
	if err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (studyRow, error) {
		var r studyRow
		p := &r.progress
		var err error
		r.card, err = scanCard(row, &r.createdAt, &p.correct, &p.incorrect, &p.lastCorrectAt, &p.lastIncorrectAt, &p.version)
		return r, err
	})
	if err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	seenRows, err := s.DB.Query(ctx,
		"SELECT card_id, COUNT(*) FROM race_events WHERE race_id = $1 AND user_id = $2 GROUP BY card_id",
		raceID, me.Id)
	if err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	defer seenRows.Close()
	seen := map[string]int{}
	for seenRows.Next() {
		var cardID string
		var n int
		if err := seenRows.Scan(&cardID, &n); err != nil {
			serverError(w, r, me.Id, err)
			return
		}
		seen[cardID] = n
	}
	if err := seenRows.Err(); err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	writeJSON(w, http.StatusOK, raceStudyQueue(dir, list, seen))
}
