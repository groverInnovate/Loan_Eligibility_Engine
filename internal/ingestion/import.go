package ingestion

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const insertBatchSize = 250

var ErrBatchInProgress = errors.New("batch is already processing")

// ImportResult is meaningful even on failure: BatchID locates the durable record.
// AcceptedRows is populated only after a confirmed commit.
type ImportResult struct {
	BatchID      string
	AcceptedRows int
}

// Import reuses the saved result for a batch ID. IDs must identify immutable
// uploads. Use a dedicated connection; pgx.Conn is not concurrent.
func Import(ctx context.Context, conn *pgx.Conn, batchID string, input io.Reader) (ImportResult, error) {
	result := ImportResult{BatchID: batchID}
	if strings.TrimSpace(batchID) == "" {
		return result, errors.New("batch ID is required")
	}
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,0))`, batchID).Scan(&locked); err != nil {
		return result, err
	}
	if !locked {
		return result, ErrBatchInProgress
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = conn.Exec(cleanup, `SELECT pg_advisory_unlock(hashtextextended($1,0))`, batchID)
	}()
	tag, err := conn.Exec(ctx, `INSERT INTO import_batches (batch_id) VALUES ($1)
		ON CONFLICT (batch_id) DO NOTHING`, batchID)
	if err != nil {
		return result, fmt.Errorf("create import batch: %w", err)
	}
	if tag.RowsAffected() == 0 {
		var status string
		var summary *string
		err := conn.QueryRow(ctx, `SELECT status,accepted_rows,error_summary
			FROM import_batches WHERE batch_id=$1`, batchID).
			Scan(&status, &result.AcceptedRows, &summary)
		if err != nil {
			return result, err
		}
		switch status {
		case "ingested":
			return result, nil
		case "failed":
			if summary != nil {
				return result, errors.New(*summary)
			}
			return result, errors.New("batch previously failed; inspect its error summary")
		case "processing":
			var inconsistent bool
			if err := conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM import_users WHERE batch_id=$1) OR EXISTS(SELECT 1 FROM outbox_events WHERE batch_id=$1)`, batchID).Scan(&inconsistent); err != nil {
				return result, err
			}
			if inconsistent {
				return result, errors.New("abandoned batch has inconsistent committed data; inspect it")
			}
		default:
			return result, errors.New("unsupported import state")
		}
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return result, recordFailure(conn, result.BatchID, 0, err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	buffer := make([]Profile, 0, insertBatchSize)
	count := 0
	_, err = Scan(input, func(p Profile) error {
		count++
		if err := ctx.Err(); err != nil {
			return err
		}
		buffer = append(buffer, p)
		if len(buffer) < insertBatchSize {
			return nil
		}
		if err := insertProfiles(ctx, tx, result.BatchID, buffer); err != nil {
			return err
		}
		buffer = buffer[:0]
		return nil
	})
	if err == nil && len(buffer) > 0 {
		err = insertProfiles(ctx, tx, result.BatchID, buffer)
	}
	if err == nil {
		tag, updateErr := tx.Exec(ctx, `UPDATE import_batches SET status='ingested',
			accepted_rows=$2, validated_rows=$2, finished_at=now()
			WHERE batch_id=$1 AND status='processing'`, result.BatchID, count)
		err = updateErr
		if err == nil && tag.RowsAffected() != 1 {
			err = errors.New("batch is no longer processing")
		}
	}
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO outbox_events (event_id,event_type,batch_id)
			VALUES ('users.ingested:' || $1,'users.ingested',$1)`, result.BatchID)
	}
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		rollbackErr := tx.Rollback(cleanup)
		cancel()
		if rollbackErr != nil {
			return result, errors.Join(err, fmt.Errorf("rollback unconfirmed; batch requires inspection: %w", rollbackErr))
		}
		return result, recordFailure(conn, result.BatchID, count, err)
	}
	if err = tx.Commit(ctx); err != nil {
		// A lost response does not prove that COMMIT failed.
		return result, fmt.Errorf("commit unconfirmed; inspect or retry the same batch ID %s: %w", result.BatchID, err)
	}
	result.AcceptedRows = count
	return result, nil
}

func insertProfiles(ctx context.Context, tx pgx.Tx, batchID string, profiles []Profile) error {
	var query strings.Builder
	query.WriteString(`INSERT INTO import_users
		(batch_id,user_id,name,email,monthly_income_paise,credit_score,employment_status,age) VALUES `)
	args := make([]any, 0, len(profiles)*8)
	for i, p := range profiles {
		if i > 0 {
			query.WriteByte(',')
		}
		query.WriteByte('(')
		for j := 0; j < 8; j++ {
			if j > 0 {
				query.WriteByte(',')
			}
			fmt.Fprintf(&query, "$%d", i*8+j+1)
		}
		query.WriteByte(')')
		args = append(args, batchID, p.UserID, p.Name, p.Email, p.MonthlyIncomePaise, p.CreditScore, p.EmploymentStatus, p.Age)
	}
	_, err := tx.Exec(ctx, query.String(), args...)
	return err
}

func recordFailure(conn *pgx.Conn, batchID string, count int, cause error) error {
	var validation *ValidationError
	var databaseError *pgconn.PgError
	terminal := errors.As(cause, &validation) || (errors.As(cause, &databaseError) &&
		(strings.HasPrefix(databaseError.Code, "22") || strings.HasPrefix(databaseError.Code, "23")))
	if !terminal {
		// Infrastructure and reader failures can retry the unchanged batch.
		return cause
	}
	// Failure recording can outlive request cancellation.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	summary := "Import failed during reading or persistence; inspect the application error."
	var record *int
	var field *string
	if errors.As(cause, &validation) {
		summary = validation.Error()
		record = &validation.Record
		field = &validation.Field
	}
	tag, err := conn.Exec(ctx, `UPDATE import_batches SET status='failed',
		validated_rows=$2, error_summary=$3, error_record=$4, error_field=$5, finished_at=now()
		WHERE batch_id=$1 AND status='processing'`, batchID, count, summary, record, field)
	if err != nil {
		return errors.Join(cause, fmt.Errorf("record failed batch: %w", err))
	}
	if tag.RowsAffected() != 1 {
		return errors.Join(cause, errors.New("failed batch state was not updated"))
	}
	return cause
}
