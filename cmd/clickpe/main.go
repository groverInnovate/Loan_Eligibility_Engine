package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"time"

	"clickpe/internal/database"
	"clickpe/internal/ingestion"
	"github.com/jackc/pgx/v5"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	usage := "usage: clickpe migrate | import <batch-id> <csv-path> | handle-event <event.json> <object-dir>"
	if len(os.Args) < 2 {
		return fmt.Errorf("%s", usage)
	}
	switch os.Args[1] {
	case "migrate":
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
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, os.Getenv("DATABASE_URL"))
	// Connection errors may include credentials from a malformed DSN; do not print.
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
