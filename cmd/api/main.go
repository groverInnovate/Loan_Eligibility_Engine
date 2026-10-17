package main

import (
	"context"
	"log"
	"os"

	"clickpe/internal/app"
	"clickpe/internal/cloud"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/awslabs/aws-lambda-go-api-proxy/httpadapter"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatal("AWS configuration unavailable")
	}
	db, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal("Database configuration unavailable")
	}
	db.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(ctx, db)
	if err != nil {
		log.Fatal("Database unavailable")
	}
	bucket := os.Getenv("UPLOAD_BUCKET")
	server := &app.Server{Pool: pool, SignUpload: cloud.Signer(s3.NewPresignClient(s3.NewFromConfig(cfg)), bucket), UploadOrigin: "https://" + bucket + ".s3." + cfg.Region + ".amazonaws.com"}
	lambda.Start(httpadapter.NewV2(server.Handler()).ProxyWithContext)
}
