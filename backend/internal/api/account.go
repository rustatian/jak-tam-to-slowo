package api

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// deleteMe deletes all backend rows owned by the signed-in user in one transaction, unlinks past race rows,
// and deletes their group when they are the last member.
func (s *Server) deleteMe(w http.ResponseWriter, r *http.Request) {
	sub := caller(r).userID
	subID, ok := parseUUID(sub)
	if !ok {
		writeNoContent(w)
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var groupID *string
		err := tx.QueryRow(ctx, "SELECT group_id FROM users WHERE id = $1", subID).Scan(&groupID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if groupID != nil {
			_, empty, err := leaveGroup(ctx, tx, sub, *groupID)
			if err != nil {
				return err
			}
			if empty {
				if _, err := tx.Exec(ctx, "DELETE FROM groups WHERE id = $1", *groupID); err != nil {
					return err
				}
			}
		}
		_, err = tx.Exec(ctx, "DELETE FROM users WHERE id = $1", subID)
		return err
	})
	if err != nil {
		serverError(w, r, sub, err)
		return
	}
	writeNoContent(w)
}
