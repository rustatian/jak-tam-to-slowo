// Command import-d1 moves the cards and the progress rows of the old D1 export into a group of Aurora DSQL, as the
// admin role. Without -write the transaction rolls back and the command only prints the counts.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/d1import"
	"github.com/rustatian/jak-tam-to-slowo/backend/internal/db"
)

func main() {
	dbURL := flag.String("database-url", os.Getenv("DATABASE_URL"), "PostgreSQL connection string")
	dir := flag.String("dir", "", "folder of the export files cards.json and card_progress.json")
	group := flag.String("group", "", "ID of the target group")
	write := flag.Bool("write", false, "keep the rows; without it the transaction rolls back")
	users := map[string]string{}
	flag.Func("user", "<old user ID>=<new user ID>; give it one time for each person", func(v string) error {
		oldID, newID, ok := strings.Cut(v, "=")
		if !ok || oldID == "" || newID == "" {
			return fmt.Errorf("want <old user ID>=<new user ID>, got %q", v)
		}
		users[oldID] = newID
		return nil
	})
	flag.Parse()
	if *dbURL == "" || *dir == "" || *group == "" || len(users) == 0 {
		flag.Usage()
		os.Exit(2)
	}

	ctx := context.Background()
	pool, err := db.OpenURL(ctx, *dbURL)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = pool.Close() }()

	rep, err := d1import.Run(ctx, pool.Pool, os.DirFS(*dir), d1import.Options{Group: *group, Users: users, Write: *write})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("translation cards written:", rep.Cards)
	fmt.Println("grammar cards left out:", rep.Grammar)
	for _, id := range slices.Sorted(maps.Keys(rep.Progress)) {
		fmt.Printf("progress rows written for %s: %d\n", id, rep.Progress[id])
	}
	if *write {
		fmt.Println("written")
	} else {
		fmt.Println("dry run: no row was written")
	}
}
