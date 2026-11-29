// Command api is the API Lambda.
package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log"
	"log/slog"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	awslambda "github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/ssm"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/api"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/apns"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/sesmail"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/vertex"
)

func main() {
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatal(err)
	}
	pool, err := db.Open(ctx, db.Config{Endpoint: os.Getenv("DSQL_ENDPOINT"), Region: cfg.Region, User: "app", Credentials: cfg.Credentials})
	if err != nil {
		log.Fatal(err)
	}
	users := cognitoidentityprovider.NewFromConfig(cfg)
	poolID := os.Getenv("USER_POOL_ID")
	mailer := sesv2.NewFromConfig(cfg)
	from := os.Getenv("MAIL_FROM")
	// The configuration set of the stack publishes the bounces and the complaints of the emails.
	configurationSet := os.Getenv("MAIL_CONFIGURATION_SET")
	functions := awslambda.NewFromConfig(cfg)
	jobsFunction := os.Getenv("JOBS_FUNCTION")
	aiClient, aiLocation, err := vertex.NewClient(ctx)
	if err != nil {
		log.Fatal(err)
	}
	push, err := newPushSender(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}
	srv := &api.Server{DB: pool, AI: vertex.Caller(aiClient, aiLocation), Push: push, EmailOf: func(ctx context.Context, sub string) (string, error) {
		// The pool uses email as the username attribute, so AdminGetUser takes the sub as the username.
		out, err := users.AdminGetUser(ctx, &cognitoidentityprovider.AdminGetUserInput{UserPoolId: &poolID, Username: &sub})
		if err != nil {
			return "", err
		}
		for _, a := range out.UserAttributes {
			if aws.ToString(a.Name) == "email" {
				return aws.ToString(a.Value), nil
			}
		}
		return "", errors.New("the user has no email attribute")
	}, Send: sesmail.Sender(mailer, from, configurationSet), StartJob: func(ctx context.Context, userID, jobID string) error {
		payload, err := json.Marshal(api.JobEvent{UserID: userID, JobID: jobID})
		if err != nil {
			return err
		}
		_, err = functions.Invoke(ctx, &awslambda.InvokeInput{FunctionName: &jobsFunction, InvocationType: types.InvocationTypeEvent, Payload: payload})
		return err
	}}
	lambda.Start(srv.Handle)
}

// newPushSender loads the APNs .p8 private key from SSM Parameter Store when APNS_KEY_ID, APNS_TEAM_ID, and
// APNS_KEY_PARAMETER are set. It returns nil when APNs is not configured yet.
func newPushSender(ctx context.Context, cfg aws.Config) (func(context.Context, apns.Notification) error, error) {
	keyID := os.Getenv("APNS_KEY_ID")
	teamID := os.Getenv("APNS_TEAM_ID")
	paramName := os.Getenv("APNS_KEY_PARAMETER")
	if keyID == "" || teamID == "" || paramName == "" {
		slog.InfoContext(ctx, "APNs push notifications disabled: APNS_KEY_ID or APNS_TEAM_ID not set")
		return nil, nil
	}
	topic := os.Getenv("APNS_TOPIC")
	if topic == "" {
		topic = "me.rustatian.slowo"
	}
	ssmClient := ssm.NewFromConfig(cfg)
	out, err := ssmClient.GetParameter(ctx, &ssm.GetParameterInput{
		Name:           &paramName,
		WithDecryption: aws.Bool(true),
	})
	if err != nil {
		return nil, err
	}
	client, err := apns.New(apns.Config{
		KeyID:         keyID,
		TeamID:        teamID,
		Topic:         topic,
		PrivateKeyPEM: []byte(aws.ToString(out.Parameter.Value)),
	})
	if err != nil {
		return nil, err
	}
	return client.Send, nil
}
