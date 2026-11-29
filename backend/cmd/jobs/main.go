// Command jobs is the Lambda function that runs the draft jobs and the grammar checks. The API function starts it
// with one event for each stored job.
package main

import (
	"context"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/api"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/vertex"
)

func main() {
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatal(err)
	}
	// cmd/migrate maps the database role app to the role of this function too.
	pool, err := db.Open(ctx, db.Config{Endpoint: os.Getenv("DSQL_ENDPOINT"), Region: cfg.Region, User: "app", Credentials: cfg.Credentials})
	if err != nil {
		log.Fatal(err)
	}
	aiClient, aiLocation, err := vertex.NewClient(ctx)
	if err != nil {
		log.Fatal(err)
	}
	lambda.Start((&api.Server{DB: pool, AI: vertex.Caller(aiClient, aiLocation)}).RunJob)
}
