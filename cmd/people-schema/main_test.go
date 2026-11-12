package main

import (
	"database/sql"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

func invoke(t *testing.T, args ...string) error {
	t.Helper()
	previousArgs, previousFlags := os.Args, flag.CommandLine
	defer func() { os.Args = previousArgs; flag.CommandLine = previousFlags }()
	os.Args = append([]string{"people-schema"}, args...)
	flag.CommandLine = flag.NewFlagSet("people-schema", flag.ContinueOnError)
	return run()
}

func TestCommandNeverCreatesMissingSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")
	if err := invoke(t, "-db", path, "-operation", "migrate"); err == nil {
		t.Fatal("missing source accepted")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("missing source was created")
	}
}

func TestCommandMigratesAndValidatesExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "people database.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE employees(id INTEGER PRIMARY KEY,name TEXT,is_admin INTEGER);
CREATE TABLE people(id INTEGER PRIMARY KEY,person_key TEXT,display_name TEXT,is_active INTEGER,inactive_at_utc INTEGER,created_at_utc INTEGER,updated_at_utc INTEGER);
CREATE TABLE person_badge_history(id INTEGER PRIMARY KEY,person_id INTEGER,anviz_employee_id INTEGER,card_serial INTEGER,valid_from_utc INTEGER,valid_to_utc INTEGER,boundary_quality TEXT,reason TEXT,created_by TEXT,created_at_utc INTEGER,voided_at_utc INTEGER,void_reason TEXT);
CREATE TABLE records(id INTEGER PRIMARY KEY,employee_id INTEGER,timestamp TEXT);
CREATE TABLE device_raw_records(id INTEGER PRIMARY KEY,employee_id INTEGER,parsed_timestamp TEXT);
INSERT INTO employees VALUES(42,'Esempio',0);
INSERT INTO records VALUES(1,42,'2026-11-11 08:30:00');`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err = invoke(t, "-db", path, "-operation", "validate"); err == nil {
		t.Fatal("unmigrated source accepted")
	}
	for _, operation := range []string{"migrate", "migrate", "validate"} {
		if err = invoke(t, "-db", path, "-operation", operation); err != nil {
			t.Fatal(operation, err)
		}
	}
	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var people, records, profiles int
	if err = db.QueryRow(`SELECT (SELECT COUNT(*) FROM people),(SELECT COUNT(*) FROM records),(SELECT COUNT(*) FROM people_profile_observations)`).Scan(&people, &records, &profiles); err != nil || people != 0 || records != 1 || profiles != 0 {
		t.Fatalf("migration changed existing data: %d/%d/%d %v", people, records, profiles, err)
	}
}
