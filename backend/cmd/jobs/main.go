// Command jobs is the Lambda function that runs the draft jobs and the grammar checks. The API function starts it
// with one event for each stored job.
package main

import (
	"context"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/api"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/vertex"
)

func main() {
	ctx := context.Background()
	pool, err := db.OpenURL(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = pool.Close() }()
	aiClient, aiLocation, err := vertex.NewClient(ctx)
	if err != nil {
		log.Fatal(err)
	}
	lambda.Start((&api.Server{DB: pool.Pool, AI: vertex.Caller(aiClient, aiLocation)}).RunJob)
}
