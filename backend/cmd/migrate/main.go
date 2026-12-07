// Command migrate applies SQL migrations to Cloud SQL PostgreSQL (via IAM auth) or a PostgreSQL URL.
// With -app-role or CLOUDSQL_APP_ROLE it also grants DML privileges to the API role and revokes schema_migrations access.
package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
	"github.com/rustatian/jak-tam-to-slowo/backend/migrations"
)

func main() {
	urlFlag := flag.String("database-url", "", "PostgreSQL connection string (or set DATABASE_URL)")
	instanceFlag := flag.String("instance", "", "Cloud SQL instance connection name (or set CLOUDSQL_INSTANCE)")
	userFlag := flag.String("user", "", "Cloud SQL IAM database user (or set CLOUDSQL_USER)")
	databaseFlag := flag.String("database", "", "Cloud SQL database name (or set CLOUDSQL_DATABASE)")
	appRoleFlag := flag.String("app-role", "", "PostgreSQL role to grant DML privileges (or set CLOUDSQL_APP_ROLE)")
	publicIPFlag := flag.Bool("public-ip", false, "connect via Cloud SQL public IP instead of private IP")
	flag.Parse()

	dbURL := cmp.Or(*urlFlag, os.Getenv("DATABASE_URL"))
	instance := cmp.Or(*instanceFlag, os.Getenv("CLOUDSQL_INSTANCE"))
	user := cmp.Or(*userFlag, os.Getenv("CLOUDSQL_USER"))
	database := cmp.Or(*databaseFlag, os.Getenv("CLOUDSQL_DATABASE"), "slowo")
	appRole := cmp.Or(*appRoleFlag, os.Getenv("CLOUDSQL_APP_ROLE"))

	if (dbURL == "") == (instance == "") {
		log.Fatal("set either -database-url/DATABASE_URL or -instance/CLOUDSQL_INSTANCE")
	}

	ctx := context.Background()
	var pool *db.Pool
	var err error
	if dbURL != "" {
		pool, err = db.OpenURL(ctx, dbURL)
	} else {
		pool, err = db.Open(ctx, db.Config{Instance: instance, User: user, Database: database, PublicIP: *publicIPFlag})
	}
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = pool.Close() }()

	applied, err := db.Migrate(ctx, pool.Pool, migrations.FS)
	for _, v := range applied {
		fmt.Println("applied", v)
	}
	if err != nil {
		log.Fatal(err)
	}
	if appRole != "" {
		if err := db.GrantAppRole(ctx, pool.Pool, appRole); err != nil {
			log.Fatal(err)
		}
		fmt.Println("role ready", appRole)
	}
}
