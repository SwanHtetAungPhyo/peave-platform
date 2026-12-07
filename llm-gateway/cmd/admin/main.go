// Command admin creates an admin directly in the database, or sets a new password
// for an existing one. Use it for the first admin or a forgotten password.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"
	"golang.org/x/term"

	"peave.ai.llm.gateway/internal/db"
	"peave.ai.llm.gateway/internal/services/adminsession"
)

// userID matches the ID in CreateUserRequest in api/openapi.yaml, and generated IDs.
var userID = regexp.MustCompile(`^([a-z0-9][a-z0-9._@-]{0,63}|usr_[A-Z0-9]+)$`)

func main() {
	log.SetFlags(0)
	id := flag.String("id", "", "ID to sign in with, such as ann")
	name := flag.String("name", "", "name of a new admin; the ID if empty")
	flag.Parse()
	if !userID.MatchString(*id) {
		log.Fatal("-id is needed, with lowercase letters, digits and . _ @ - only, such as: go run ./cmd/admin -id ann")
	}
	if *name == "" {
		name = id
	}

	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Fatal("cannot load .env: check its syntax and permissions")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		log.Fatal("DATABASE_URL is not set")
	}
	password, err := readPassword()
	if err != nil {
		log.Fatal(err)
	}
	hash, err := adminsession.HashPassword(password)
	if err != nil {
		log.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		log.Fatal("cannot connect to Postgres: check DATABASE_URL and that the server is running")
	}
	defer conn.Close(ctx)
	if err := db.New(conn).PutAdmin(ctx, db.PutAdminParams{ID: *id, Name: *name, PasswordHash: &hash}); err != nil {
		log.Fatalf("save admin: %v (did you run make migrate?)", err)
	}
	fmt.Printf("%s can now sign in.\n", *id)
}

// readPassword asks twice without showing the input, or reads one line from a pipe.
func readPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", errors.New("no password on standard input")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	var answers [2]string
	for i, prompt := range []string{"Password (12 characters or more): ", "Same password again: "} {
		fmt.Fprint(os.Stderr, prompt)
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		answers[i] = string(b)
	}
	if answers[0] != answers[1] {
		return "", errors.New("the passwords are different")
	}
	return answers[0], nil
}
