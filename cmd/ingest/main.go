package main

import (
	"context"
	"log"
	"os"

	"clickpe/internal/cloud"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func main() {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Fatal("AWS configuration unavailable")
	}
	handler := &cloud.Importer{Objects: s3.NewFromConfig(cfg), Bucket: os.Getenv("UPLOAD_BUCKET"), DSN: os.Getenv("DATABASE_URL")}
	lambda.Start(handler.Handle)
}
