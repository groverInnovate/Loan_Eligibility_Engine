package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path"
	"syscall"
	"time"

	"clickpe/internal/app"
	"clickpe/internal/database"
	"clickpe/internal/ingestion"
	"clickpe/internal/relay"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	usage := "usage: clickpe serve | migrate | import <batch-id> <csv-path> | handle-event <event.json> <object-dir> | relay | relay-once"
	if len(os.Args) < 2 {
		return fmt.Errorf("%s", usage)
	}
	switch os.Args[1] {
	case "serve", "migrate", "relay", "relay-once":
		if len(os.Args) != 2 {
			return fmt.Errorf("%s", usage)
		}
	case "import", "handle-event":
		if len(os.Args) != 4 {
			return fmt.Errorf("%s", usage)
		}
	default:
		return fmt.Errorf("%s", usage)
	}
	if os.Getenv("DATABASE_URL") == "" {
		return fmt.Errorf("set DATABASE_URL for the application database")
	}
	if os.Args[1] == "serve" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		root := os.Getenv("UPLOAD_DIR")
		if root == "" {
			root = "tmp/uploads"
		}
		address := os.Getenv("APP_ADDR")
		if address == "" {
			address = "127.0.0.1:8080"
		}
		fmt.Println("Upload UI/API listening at http://" + address)
		return app.Run(ctx, os.Getenv("DATABASE_URL"), root, address)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	if os.Args[1] == "relay" {
		cancel()
		ctx, cancel = signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	}
	defer cancel()
	if os.Args[1] == "relay" || os.Args[1] == "relay-once" {
		webhookURL, token := os.Getenv("RELAY_WEBHOOK_URL"), os.Getenv("RELAY_WEBHOOK_TOKEN")
		if webhookURL == "" || token == "" {
			return fmt.Errorf("set RELAY_WEBHOOK_URL and RELAY_WEBHOOK_TOKEN")
		}
		config, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
		if err != nil {
			return fmt.Errorf("invalid database configuration")
		}
		config.MaxConns = 1
		pool, err := pgxpool.NewWithConfig(ctx, config)
		if err != nil {
			return fmt.Errorf("database pool initialization failed")
		}
		defer pool.Close()
		if os.Args[1] == "relay" {
			fmt.Println("Outbox relay polling for pending events.")
		}
		for {
			attempted, err := relay.DispatchPooled(ctx, pool, webhookURL, token)
			if os.Args[1] == "relay-once" {
				fmt.Printf("attempted=%t\n", attempted)
				return err
			}
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, "relay:", err)
			}
			if attempted && err == nil {
				continue
			}
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(3 * time.Second):
			}
		}
	}
	conn, err := pgx.Connect(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return fmt.Errorf("database connection failed; check configuration and service health")
	}
	defer conn.Close(context.Background())
	if os.Args[1] == "migrate" {
		if err := database.Migrate(ctx, conn); err != nil {
			return fmt.Errorf("migration failed: %w", err)
		}
		fmt.Println("Application migrations are up to date.")
		return nil
	}
	if os.Args[1] == "handle-event" {
		event, err := os.Open(os.Args[2])
		if err != nil {
			return err
		}
		defer event.Close()
		root, err := os.OpenRoot(os.Args[3])
		if err != nil {
			return err
		}
		defer root.Close()
		results, handleErr := ingestion.HandleSQSEvent(ctx, conn, event, func(bucket, key string) (io.ReadCloser, error) {
			return root.Open(path.Join(bucket, key))
		})
		if err := json.NewEncoder(os.Stdout).Encode(results); err != nil {
			return err
		}
		return handleErr
	}
	f, err := os.Open(os.Args[3])
	if err != nil {
		return fmt.Errorf("open CSV: %w", err)
	}
	defer f.Close()
	result, importErr := ingestion.Import(ctx, conn, os.Args[2], f)
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		return err
	}
	return importErr
}
