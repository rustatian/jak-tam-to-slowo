package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/aws/aws-lambda-go/events"
	"github.com/jackc/pgx/v5"
)

// deleteMe deletes all backend rows owned by the signed-in user in one transaction, unlinks past race rows,
// and deletes their group when they are the last member.
func (s *Server) deleteMe(ctx context.Context, req events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	sub := subject(req)
	if sub == "" {
		return jsonResponse(http.StatusUnauthorized, Error{Message: "unauthorized"})
	}
	subID, ok := parseUUID(sub)
	if !ok {
		return noContent()
	}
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
		return serverError(ctx, req, sub, err)
	}
	return noContent()
}
