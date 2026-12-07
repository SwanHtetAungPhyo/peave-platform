// Command adminkey creates an admin key directly in the database. Use it for the
// first key; after that, create keys with POST /admin/keys.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"

	"peave.ai.llm.gateway/internal/db"
	"peave.ai.llm.gateway/internal/services/apikey"
)

// teamID matches the TeamId schema in api/openapi.yaml.
var teamID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func main() {
	log.SetFlags(0)
	team := flag.String("team", "platform", "team that owns the key, created if missing")
	name := flag.String("name", "first-admin", "name of the key")
	flag.Parse()
	if !teamID.MatchString(*team) {
		log.Fatal("-team must be lowercase letters, digits and hyphens")
	}

	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Fatal("cannot load .env: check its syntax and permissions")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		log.Fatal("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		log.Fatal("cannot connect to Postgres: check DATABASE_URL and that the server is running")
	}
	defer conn.Close(ctx)

	q := db.New(conn)
	if err := q.CreateTeamIfMissing(ctx, *team); err != nil {
		log.Fatalf("create team: %v", err)
	}
	key, id, hash := apikey.New()
	if _, err := q.CreateAPIKey(ctx, db.CreateAPIKeyParams{ID: id, TeamID: *team, Name: *name, Scope: "admin", SecretHash: hash}); err != nil {
		log.Fatalf("create key: %v", err)
	}
	fmt.Fprintln(os.Stderr, "Admin key, shown only once:")
	fmt.Println(key)
}
