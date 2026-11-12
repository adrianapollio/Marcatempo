// integration-schema prepares export metadata on an existing, backed-up copy.
// It never contacts Keycloak and never creates a missing attendance database.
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

	"marcatempo/internal/integration"
	_ "modernc.org/sqlite"
)

func run() error {
	path := flag.String("db", "", "Existing database, after backup and rehearsal")
	operation := flag.String("operation", "", "migrate, validate or rotate-epoch")
	environment := flag.String("environment", "", "Deployment environment")
	source := flag.String("source-id", "", "Stable application source ID, not a device ID")
	issuer := flag.String("issuer", "", "Exact HTTPS issuer; no network connection is performed")
	flag.Parse()
	if *path == "" || (*operation != "migrate" && *operation != "validate" && *operation != "rotate-epoch") {
		return errors.New("existing db and explicit operation are required")
	}
	info, err := os.Stat(*path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("existing database file required")
	}
	abs, err := filepath.Abs(*path)
	if err != nil {
		return err
	}
	// Use an absolute SQLite file URI without introducing an authority for a
	// Windows drive (file:C:/..., rather than file://C:/...). Escape path data.
	u := url.URL{Path: filepath.ToSlash(abs)}
	query := url.Values{"mode": []string{"rw"}}
	if *operation == "validate" {
		query.Set("mode", "ro")
	}
	db, err := sql.Open("sqlite", "file:"+u.EscapedPath()+"?"+query.Encode())
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON;"); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	scope := integration.Scope{Environment: *environment, SourceID: *source, Issuer: *issuer}
	switch *operation {
	case "migrate":
		err = integration.Migrate(ctx, db, scope)
	case "validate":
		err = integration.Validate(ctx, db, scope)
	case "rotate-epoch":
		err = integration.RotateEpoch(ctx, db, scope)
	}
	if err != nil {
		return err
	}
	fmt.Println("Integration schema operation completed; attendance and local identifiers preserved.")
	return nil
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
