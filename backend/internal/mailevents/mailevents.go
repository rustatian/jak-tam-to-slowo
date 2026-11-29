// Package mailevents records what Amazon SES reports about the invitation emails, and deletes the expired
// invitations and the old job rows on a schedule.
package mailevents

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/aws/aws-lambda-go/events"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
)

// deleteBatch is the maximum number of rows deleted in one transaction, well under Aurora DSQL's 3,000-row limit.
// https://docs.aws.amazon.com/aurora-dsql/latest/userguide/CHAP_quotas.html#SECTION_database-limits
const deleteBatch = 1000

// Handler receives the events of the invitation emails from Amazon EventBridge, and the event of the schedule.
type Handler struct {
	DB *pgxpool.Pool
}

// detail is the part of an event that names the email. The API sends each invitation email with the message tag
// "invitation", whose value is the ID of the invitation. A tag has a list of values.
// https://docs.aws.amazon.com/ses/latest/dg/monitoring-eventbridge.html
type detail struct {
	Mail struct {
		Tags map[string][]string `json:"tags"`
	} `json:"mail"`
}

// Handle marks the invitation of a bounce or a complaint event, and deletes the expired invitations and the job
// rows that are older than 1 hour on the event of the schedule. It writes no part of an event into the log,
// because a mail event has the address of the invited person.
func (h *Handler) Handle(ctx context.Context, event events.EventBridgeEvent) error {
	var failure string
	switch event.DetailType {
	case "Scheduled Event":
		if err := h.deleteExpiredInvitations(ctx); err != nil {
			return err
		}
		return h.deleteOldJobs(ctx)
	case "Email Bounced":
		// Every bounce counts, also a transient one. An automatic reply of the receiver can cause a transient
		// bounce for an email that arrived, and the event does not tell the two apart.
		// https://docs.aws.amazon.com/ses/latest/dg/notification-contents.html#bounce-types
		failure = "bounce"
	case "Email Complaint Received":
		failure = "complaint"
	default:
		return fmt.Errorf("unexpected detail type %q", event.DetailType)
	}
	var d detail
	if err := json.Unmarshal(event.Detail, &d); err != nil {
		return err
	}
	ids := d.Mail.Tags["invitation"]
	if len(ids) == 0 {
		return nil
	}
	var id pgtype.UUID
	if err := id.Scan(ids[0]); err != nil {
		return nil
	}
	// The invitation can be gone, so zero changed rows is no error.
	return db.Tx(ctx, h.DB, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE invitations SET failure = $1 WHERE id = $2", failure, id)
		return err
	})
}

func (h *Handler) deleteExpiredInvitations(ctx context.Context) error {
	for {
		var n int
		if err := db.Tx(ctx, h.DB, func(tx pgx.Tx) error {
			n = 0
			rows, err := tx.Query(ctx, "SELECT id FROM invitations WHERE expires_at <= now() LIMIT $1", deleteBatch)
			if err != nil {
				return err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[pgtype.UUID])
			if err != nil {
				return err
			}
			n = len(ids)
			if n == 0 {
				return nil
			}
			_, err = tx.Exec(ctx, "DELETE FROM invitations WHERE id = ANY($1)", ids)
			return err
		}); err != nil {
			return err
		}
		if n < deleteBatch {
			return nil
		}
	}
}

func (h *Handler) deleteOldJobs(ctx context.Context) error {
	type jobKey struct {
		userID string
		id     pgtype.UUID
	}
	for {
		var n int
		if err := db.Tx(ctx, h.DB, func(tx pgx.Tx) error {
			n = 0
			rows, err := tx.Query(ctx, "SELECT user_id, id FROM jobs WHERE created_at < now() - interval '1 hour' LIMIT $1", deleteBatch)
			if err != nil {
				return err
			}
			keys, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (jobKey, error) {
				var k jobKey
				err := row.Scan(&k.userID, &k.id)
				return k, err
			})
			if err != nil {
				return err
			}
			n = len(keys)
			if n == 0 {
				return nil
			}
			var batch pgx.Batch
			for _, k := range keys {
				batch.Queue("DELETE FROM jobs WHERE user_id = $1 AND id = $2", k.userID, k.id)
			}
			return tx.SendBatch(ctx, &batch).Close()
		}); err != nil {
			return err
		}
		if n < deleteBatch {
			return nil
		}
	}
}
