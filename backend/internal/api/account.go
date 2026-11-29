package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/aws/aws-lambda-go/events"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
)

// defaultDeleteBatchSize keeps every delete transaction well below Aurora DSQL's 3,000-row transaction limit.
// https://docs.aws.amazon.com/aurora-dsql/latest/userguide/CHAP_quotas.html#SECTION_database-limits
const defaultDeleteBatchSize = 500

func (s *Server) batchSize() int {
	if s.deleteBatchSize > 0 {
		return s.deleteBatchSize
	}
	return defaultDeleteBatchSize
}

type pair[A, B any] struct {
	a A
	b B
}

func scanString(row pgx.CollectableRow) (string, error) {
	var v string
	return v, row.Scan(&v)
}

func scanPair[A, B any](row pgx.CollectableRow) (pair[A, B], error) {
	var p pair[A, B]
	return p, row.Scan(&p.a, &p.b)
}

// runBatched selects up to limit keys per transaction and executes one batched write statement per key until done.
func runBatched[T any](
	ctx context.Context,
	pool *pgxpool.Pool,
	limit int,
	selectSQL string,
	selectArg any,
	scan func(pgx.CollectableRow) (T, error),
	queue func(batch *pgx.Batch, item T),
) error {
	for {
		var count int
		err := db.Tx(ctx, pool, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, selectSQL, selectArg, limit)
			if err != nil {
				return err
			}
			items, err := pgx.CollectRows(rows, scan)
			if err != nil {
				return err
			}
			count = len(items)
			if count == 0 {
				return nil
			}
			var batch pgx.Batch
			for _, item := range items {
				queue(&batch, item)
			}
			br := tx.SendBatch(ctx, &batch)
			for range count {
				if _, err := br.Exec(); err != nil {
					_ = br.Close()
					return err
				}
			}
			return br.Close()
		})
		if err != nil {
			return err
		}
		if count < limit {
			return nil
		}
	}
}

// deleteEmptyGroup removes all dependent rows of a group that has no remaining members in batches, then deletes
// the group row itself.
func (s *Server) deleteEmptyGroup(ctx context.Context, groupID string) error {
	limit := s.batchSize()
	if err := runBatched(ctx, s.DB, limit,
		"SELECT cp.card_id, cp.user_id FROM card_progress cp JOIN cards c ON c.id = cp.card_id WHERE c.group_id = $1 LIMIT $2",
		groupID, scanPair[string, string], func(b *pgx.Batch, p pair[string, string]) {
			b.Queue("DELETE FROM card_progress WHERE card_id = $1 AND user_id = $2", p.a, p.b)
		}); err != nil {
		return err
	}
	if err := runBatched(ctx, s.DB, limit,
		"SELECT id FROM cards WHERE group_id = $1 LIMIT $2",
		groupID, scanString, func(b *pgx.Batch, id string) {
			b.Queue("DELETE FROM cards WHERE group_id = $1 AND id = $2", groupID, id)
		}); err != nil {
		return err
	}
	if err := runBatched(ctx, s.DB, limit,
		"SELECT e.race_id, e.version FROM race_events e JOIN races r ON r.id = e.race_id WHERE r.group_id = $1 LIMIT $2",
		groupID, scanPair[string, int], func(b *pgx.Batch, p pair[string, int]) {
			b.Queue("DELETE FROM race_events WHERE race_id = $1 AND version = $2", p.a, p.b)
		}); err != nil {
		return err
	}
	if err := runBatched(ctx, s.DB, limit,
		"SELECT p.race_id, p.id FROM race_participants p JOIN races r ON r.id = p.race_id WHERE r.group_id = $1 LIMIT $2",
		groupID, scanPair[string, string], func(b *pgx.Batch, p pair[string, string]) {
			b.Queue("DELETE FROM race_participants WHERE race_id = $1 AND id = $2", p.a, p.b)
		}); err != nil {
		return err
	}
	if err := runBatched(ctx, s.DB, limit,
		"SELECT id FROM races WHERE group_id = $1 LIMIT $2",
		groupID, scanString, func(b *pgx.Batch, id string) {
			b.Queue("DELETE FROM races WHERE group_id = $1 AND id = $2", groupID, id)
		}); err != nil {
		return err
	}
	if err := runBatched(ctx, s.DB, limit,
		"SELECT id FROM invitations WHERE group_id = $1 LIMIT $2",
		groupID, scanString, func(b *pgx.Batch, id string) {
			b.Queue("DELETE FROM invitations WHERE id = $1", id)
		}); err != nil {
		return err
	}
	return db.Tx(ctx, s.DB, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "DELETE FROM groups g WHERE g.id = $1 AND NOT EXISTS (SELECT 1 FROM users u WHERE u.group_id = g.id)", groupID)
		return err
	})
}

// deleteMe deletes all backend rows owned by the signed-in user in batches, unlinks their past race rows,
// deletes their group in batches when they are the last member, and removes the user row.
func (s *Server) deleteMe(ctx context.Context, req events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	sub := subject(req)
	if sub == "" {
		return jsonResponse(http.StatusUnauthorized, Error{Message: "unauthorized"})
	}
	var found bool
	var emptyGroupID string
	err := db.Tx(ctx, s.DB, func(tx pgx.Tx) error {
		found = false
		emptyGroupID = ""
		var groupID *string
		err := tx.QueryRow(ctx, "SELECT group_id FROM users WHERE id = $1", sub).Scan(&groupID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		if groupID == nil {
			return nil
		}
		_, empty, err := leaveGroup(ctx, tx, sub, *groupID)
		if err != nil {
			return err
		}
		if empty {
			emptyGroupID = *groupID
		}
		return nil
	})
	if err != nil {
		return serverError(ctx, req, sub, err)
	}
	if !found {
		return noContent()
	}
	if emptyGroupID != "" {
		if err := s.deleteEmptyGroup(ctx, emptyGroupID); err != nil {
			return serverError(ctx, req, sub, err)
		}
	}
	limit := s.batchSize()
	if err := runBatched(ctx, s.DB, limit,
		"SELECT card_id FROM card_progress WHERE user_id = $1 LIMIT $2",
		sub, scanString, func(b *pgx.Batch, cardID string) {
			b.Queue("DELETE FROM card_progress WHERE card_id = $1 AND user_id = $2", cardID, sub)
		}); err != nil {
		return serverError(ctx, req, sub, err)
	}
	if err := runBatched(ctx, s.DB, limit,
		"SELECT attempt_id FROM reviews WHERE user_id = $1 LIMIT $2",
		sub, scanString, func(b *pgx.Batch, attemptID string) {
			b.Queue("DELETE FROM reviews WHERE user_id = $1 AND attempt_id = $2", sub, attemptID)
		}); err != nil {
		return serverError(ctx, req, sub, err)
	}
	if err := runBatched(ctx, s.DB, limit,
		"SELECT token FROM devices WHERE user_id = $1 LIMIT $2",
		sub, scanString, func(b *pgx.Batch, token string) {
			b.Queue("DELETE FROM devices WHERE token = $1", token)
		}); err != nil {
		return serverError(ctx, req, sub, err)
	}
	if err := runBatched(ctx, s.DB, limit,
		"SELECT id FROM jobs WHERE user_id = $1 LIMIT $2",
		sub, scanString, func(b *pgx.Batch, id string) {
			b.Queue("DELETE FROM jobs WHERE user_id = $1 AND id = $2", sub, id)
		}); err != nil {
		return serverError(ctx, req, sub, err)
	}
	if err := runBatched(ctx, s.DB, limit,
		"SELECT id FROM invitations WHERE invited_by = $1 LIMIT $2",
		sub, scanString, func(b *pgx.Batch, id string) {
			b.Queue("UPDATE invitations SET invited_by = NULL WHERE id = $1", id)
		}); err != nil {
		return serverError(ctx, req, sub, err)
	}
	if err := runBatched(ctx, s.DB, limit,
		"SELECT group_id, id FROM races WHERE created_by = $1 LIMIT $2",
		sub, scanPair[string, string], func(b *pgx.Batch, p pair[string, string]) {
			b.Queue("UPDATE races SET created_by = NULL WHERE group_id = $1 AND id = $2", p.a, p.b)
		}); err != nil {
		return serverError(ctx, req, sub, err)
	}
	if err := runBatched(ctx, s.DB, limit,
		"SELECT group_id, id FROM races WHERE winner_id = $1 LIMIT $2",
		sub, scanPair[string, string], func(b *pgx.Batch, p pair[string, string]) {
			b.Queue("UPDATE races SET winner_id = NULL WHERE group_id = $1 AND id = $2", p.a, p.b)
		}); err != nil {
		return serverError(ctx, req, sub, err)
	}
	if err := runBatched(ctx, s.DB, limit,
		"SELECT race_id, id FROM race_participants WHERE user_id = $1 LIMIT $2",
		sub, scanPair[string, string], func(b *pgx.Batch, p pair[string, string]) {
			b.Queue("UPDATE race_participants SET user_id = NULL WHERE race_id = $1 AND id = $2", p.a, p.b)
		}); err != nil {
		return serverError(ctx, req, sub, err)
	}
	if err := runBatched(ctx, s.DB, limit,
		"SELECT race_id, version FROM race_events WHERE user_id = $1 LIMIT $2",
		sub, scanPair[string, int], func(b *pgx.Batch, p pair[string, int]) {
			b.Queue("UPDATE race_events SET user_id = NULL WHERE race_id = $1 AND version = $2", p.a, p.b)
		}); err != nil {
		return serverError(ctx, req, sub, err)
	}
	if err := db.Tx(ctx, s.DB, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "DELETE FROM users WHERE id = $1", sub)
		return err
	}); err != nil {
		return serverError(ctx, req, sub, err)
	}
	return noContent()
}
