// identity-links is an explicit migration/delivery tool for ERP decisions.
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"marcatempo/internal/identitylink"
	_ "modernc.org/sqlite"
)

func run() error {
	databasePath := flag.String("db", "", "Existing Marcatempo database (never created automatically)")
	operation := flag.String("operation", "", "migrate or apply")
	environment := flag.String("environment", "", "Expected deployment environment")
	sourceID := flag.String("source-id", "", "Expected Marcatempo source identity")
	issuer := flag.String("issuer", "", "Expected OIDC issuer")
	manifestPath := flag.String("manifest", "", "ERP-confirmed identity decisions JSON")
	flag.Parse()
	if *databasePath == "" || *environment == "" || *sourceID == "" || *issuer == "" ||
		(*operation != "migrate" && *operation != "apply") {
		return fmt.Errorf("db, operation, environment, source-id and issuer are required")
	}
	info, err := os.Stat(*databasePath)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("existing database file is required")
	}
	db, err := sql.Open("sqlite", *databasePath)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000;"); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope := identitylink.Scope{Environment: *environment, SourceID: *sourceID, Issuer: *issuer}
	if *operation == "migrate" {
		if err = identitylink.Migrate(ctx, db, scope); err != nil {
			return err
		}
		fmt.Println("Identity projection schema ready; existing identifiers preserved.")
		return nil
	}
	if *manifestPath == "" {
		return fmt.Errorf("manifest is required for apply")
	}
	file, err := os.Open(*manifestPath)
	if err != nil {
		return err
	}
	defer file.Close()
	manifest, err := identitylink.Decode(file)
	if err != nil {
		return err
	}
	count, err := identitylink.Apply(ctx, db, scope, manifest)
	if err != nil {
		return err
	}
	fmt.Printf("Applied %d identity decisions with transaction receipts.\n", count)
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
