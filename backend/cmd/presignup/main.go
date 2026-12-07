// Command presignup is the Lambda function that Amazon Cognito calls before each sign-up. It lets a sign-up pass
// only with the token of a pending invitation.
package main

import (
	"context"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/api"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
)

func main() {
	ctx := context.Background()
	pool, err := db.OpenURL(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = pool.Close() }()
	lambda.Start((&api.Server{DB: pool.Pool}).PreSignUp)
}
