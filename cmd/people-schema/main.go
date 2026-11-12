package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"marcatempo/internal/onboarding"
	_ "modernc.org/sqlite"
)

func run() error {
	path := flag.String("db", "", "Existing database, after backup and rehearsal")
	op := flag.String("operation", "", "migrate or validate; never creates people or badge assignments")
	flag.Parse()
	if *path == "" || (*op != "migrate" && *op != "validate") {
		return errors.New("existing db and explicit migrate/validate operation required")
	}
	info, err := os.Stat(*path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("existing database file required")
	}
	abs, err := filepath.Abs(*path)
	if err != nil {
		return err
	}
	u := url.URL{Path: filepath.ToSlash(abs)}
	mode := "rw"
	if *op == "validate" {
		mode = "ro"
	}
	db, err := sql.Open("sqlite", "file:"+u.EscapedPath()+"?mode="+mode+"&_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if *op == "migrate" {
		err = onboarding.Migrate(ctx, db)
	} else {
		err = onboarding.Validate(ctx, db)
	}
	if err != nil {
		return err
	}
	fmt.Println("Local people onboarding schema ready; attendance and existing identities preserved.")
	return nil
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
