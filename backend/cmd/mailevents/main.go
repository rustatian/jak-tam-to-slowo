// Command mailevents is the Lambda function for the Amazon SES events of the invitation emails and for the
// schedule that deletes the expired invitations.
package main

import (
	"context"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/mailevents"
)

func main() {
	ctx := context.Background()
	pool, err := db.OpenURL(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = pool.Close() }()
	lambda.Start((&mailevents.Handler{DB: pool.Pool}).Handle)
}
