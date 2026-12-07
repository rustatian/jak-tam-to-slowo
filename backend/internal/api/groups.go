package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

var (
	errInGroup   = errors.New("the user is in a group")
	errNotMember = errors.New("the user is not a member of the group")
)

// member returns the signed-in user when the user is a member of the group in the path.
// Otherwise it writes the HTTP error response and returns ok=false. A handler passes the path's group ID to SQL
// only after this check: PostgreSQL refuses a uuid parameter that is not a UUID (SQLSTATE 22P02).
// https://www.postgresql.org/docs/18/errcodes-appendix.html
func (s *Server) member(w http.ResponseWriter, r *http.Request) (Me, bool) {
	sub := caller(r).userID
	me, found, err := readUser(r.Context(), s.DB, sub)
	if err != nil {
		serverError(w, r, sub, err)
		return Me{}, false
	}
	if !found {
		writeJSON(w, http.StatusUnauthorized, Error{Message: "unauthorized"})
		return Me{}, false
	}
	if me.GroupId == nil || *me.GroupId != r.PathValue("groupId") {
		writeJSON(w, http.StatusForbidden, Error{Message: "not a member of this group"})
		return Me{}, false
	}
	return me, true
}

// createGroup makes a group with the signed-in user as its first member.
func (s *Server) createGroup(w http.ResponseWriter, r *http.Request) {
	sub := caller(r).userID
	var body GroupCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	name, ok := trimmedText(body.Name, 40)
	if !ok {
		writeJSON(w, http.StatusBadRequest, Error{Message: "name must have 1 to 40 characters"})
		return
	}
	ctx := r.Context()
	var group Group
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "INSERT INTO groups (name) VALUES ($1) RETURNING id, name, created_at", name).
			Scan(&group.Id, &group.Name, &group.CreatedAt); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "UPDATE users SET group_id = $1 WHERE id = $2 AND group_id IS NULL", group.Id, sub)
		if err != nil {
			return err
		}
		// The error ends the transaction, so the new group row does not stay.
		if tag.RowsAffected() == 0 {
			return errInGroup
		}
		return nil
	})
	if errors.Is(err, errInGroup) {
		writeJSON(w, http.StatusConflict, Error{Message: "already in a group"})
		return
	}
	if err != nil {
		serverError(w, r, sub, err)
		return
	}
	writeJSON(w, http.StatusCreated, group)
}

func (s *Server) getGroup(w http.ResponseWriter, r *http.Request) {
	me, ok := s.member(w, r)
	if !ok {
		return
	}
	var group Group
	if err := s.DB.QueryRow(r.Context(), "SELECT id, name, created_at FROM groups WHERE id = $1", r.PathValue("groupId")).
		Scan(&group.Id, &group.Name, &group.CreatedAt); err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	writeJSON(w, http.StatusOK, group)
}

// patchGroup changes the group fields that the body names. A field that the body leaves out keeps its value.
func (s *Server) patchGroup(w http.ResponseWriter, r *http.Request) {
	me, ok := s.member(w, r)
	if !ok {
		return
	}
	var update GroupUpdate
	if !decodeJSON(w, r, &update) {
		return
	}
	if update.Name != nil {
		name, ok := trimmedText(*update.Name, 40)
		if !ok {
			writeJSON(w, http.StatusBadRequest, Error{Message: "name must have 1 to 40 characters"})
			return
		}
		update.Name = &name
	}
	ctx := r.Context()
	groupID := r.PathValue("groupId")
	var group Group
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "UPDATE groups SET name = COALESCE($2, name) WHERE id = $1 RETURNING id, name, created_at", groupID, update.Name).
			Scan(&group.Id, &group.Name, &group.CreatedAt)
	})
	if err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	writeJSON(w, http.StatusOK, group)
}

func (s *Server) listMembers(w http.ResponseWriter, r *http.Request) {
	me, ok := s.member(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	rows, err := s.DB.Query(ctx, "SELECT id, display_name FROM users WHERE group_id = $1", r.PathValue("groupId"))
	if err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	members, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Member, error) {
		var m Member
		err := row.Scan(&m.Id, &m.DisplayName)
		return m, err
	})
	if err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	// C.UTF-8 sorts by Unicode code point, so Polish ordering uses golang.org/x/text/collate.
	// A Collator keeps the state of a comparison in itself, so each call makes its own.
	polish := collate.New(language.Polish)
	slices.SortFunc(members, func(a, b Member) int {
		return cmp.Or(polish.CompareString(a.DisplayName, b.DisplayName), cmp.Compare(a.Id, b.Id))
	})
	writeJSON(w, http.StatusOK, GroupMembers{Members: members})
}

// removeMember takes a user out of the group. A member who names their own ID leaves.
func (s *Server) removeMember(w http.ResponseWriter, r *http.Request) {
	me, ok := s.member(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	groupID := r.PathValue("groupId")
	targetUserID := r.PathValue("userId")
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		wasMember, empty, err := leaveGroup(ctx, tx, targetUserID, groupID)
		if err != nil {
			return err
		}
		if !wasMember {
			return errNotMember
		}
		if empty {
			_, err = tx.Exec(ctx, "DELETE FROM groups WHERE id = $1", groupID)
			return err
		}
		return nil
	})
	if errors.Is(err, errNotMember) {
		writeJSON(w, http.StatusNotFound, Error{Message: "member not found"})
		return
	}
	if err != nil {
		serverError(w, r, me.Id, err)
		return
	}
	writeNoContent(w)
}

// leaveGroup removes a user from a group; wasMember reports whether the user belonged to the group and empty
// reports whether no member remains. Locking the group row with FOR NO KEY UPDATE serializes concurrent membership changes.
func leaveGroup(ctx context.Context, tx pgx.Tx, userID, groupID string) (wasMember, empty bool, err error) {
	if _, err := tx.Exec(ctx, "SELECT 1 FROM groups WHERE id = $1 FOR NO KEY UPDATE", groupID); err != nil {
		return false, false, err
	}
	targetID, ok := parseUUID(userID)
	if !ok {
		return false, false, nil
	}
	tag, err := tx.Exec(ctx, "UPDATE users SET group_id = NULL WHERE id = $1 AND group_id = $2", targetID, groupID)
	if err != nil || tag.RowsAffected() == 0 {
		return false, false, err
	}
	var hasMembers bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE group_id = $1)", groupID).Scan(&hasMembers); err != nil {
		return false, false, err
	}
	return true, !hasMembers, nil
}
