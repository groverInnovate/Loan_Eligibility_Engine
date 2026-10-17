package relay

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Event struct {
	EventID string `json:"event_id"`
	BatchID string `json:"batch_id"`
}

func DispatchPooled(ctx context.Context, pool *pgxpool.Pool, webhookURL, token string) (bool, error) {
	acquireCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := pool.Acquire(acquireCtx)
	if err != nil {
		return false, errors.New("relay database connection unavailable")
	}
	defer conn.Release()
	return DispatchOnce(ctx, conn.Conn(), webhookURL, token)
}

// DispatchOnce claims at most one due event. true means an attempt was made.
func DispatchOnce(ctx context.Context, conn *pgx.Conn, webhookURL, token string) (bool, error) {
	if webhookURL == "" || token == "" {
		return false, errors.New("webhook URL and token are required")
	}
	claim := rand.Text()
	var event Event
	var attempts int
	err := conn.QueryRow(ctx, `UPDATE outbox_events SET claim_token=$1,
		claimed_until=now()+interval '30 seconds', attempt_count=attempt_count+1
		WHERE event_id=(SELECT event_id FROM outbox_events
			WHERE delivered_at IS NULL AND next_attempt_at<=now()
			AND (claimed_until IS NULL OR claimed_until<now())
			ORDER BY created_at,event_id FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING event_id,batch_id,attempt_count`, claim).Scan(&event.EventID, &event.BatchID, &attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	err = send(ctx, webhookURL, token, event)
	cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err != nil {
		delay := 5 << min(attempts-1, 4)
		delay = min(delay, 60)
		_, recordErr := conn.Exec(cleanup, `UPDATE outbox_events SET claim_token=NULL,
			claimed_until=NULL, next_attempt_at=now()+($3 * interval '1 second'), last_error=$4
			WHERE event_id=$1 AND claim_token=$2 AND delivered_at IS NULL`, event.EventID, claim, delay, err.Error())
		return true, errors.Join(err, recordErr)
	}
	tag, err := conn.Exec(cleanup, `UPDATE outbox_events SET delivered_at=now(),
		claim_token=NULL, claimed_until=NULL, last_error=NULL
		WHERE event_id=$1 AND claim_token=$2 AND delivered_at IS NULL`, event.EventID, claim)
	if err == nil && tag.RowsAffected() != 1 {
		err = errors.New("outbox claim changed before acknowledgment")
	}
	return true, err
}

func send(ctx context.Context, webhookURL, token string, event Event) error {
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid webhook URL")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Clickpe-Token", token)
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return errors.New("webhook request failed or timed out")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("webhook returned HTTP %d", response.StatusCode)
	}
	var ack struct {
		Event
		Accepted bool `json:"accepted"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&ack); err != nil {
		return errors.New("invalid webhook acknowledgment")
	}
	if !ack.Accepted || ack.Event != event {
		return errors.New("webhook did not acknowledge this event")
	}
	return nil
}
