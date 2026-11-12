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
	os.Args = append([]string{"integration-schema"}, args...)
	flag.CommandLine = flag.NewFlagSet("integration-schema", flag.ContinueOnError)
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

func TestCommandMigratesAndValidatesWithoutCAOrNetwork(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE records(id INTEGER PRIMARY KEY,employee_id INTEGER,timestamp TEXT,action TEXT,status_code INTEGER,source TEXT,device_id INTEGER);
	 CREATE TABLE people(id INTEGER PRIMARY KEY,person_key TEXT,display_name TEXT,is_active INTEGER);
	 CREATE TABLE person_badge_history(id INTEGER PRIMARY KEY,person_id INTEGER,anviz_employee_id INTEGER,valid_from_utc INTEGER,valid_to_utc INTEGER,voided_at_utc INTEGER);
	 CREATE TABLE custom_holidays(id INTEGER PRIMARY KEY,date TEXT,description TEXT);`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"-db", path, "-environment", "test", "-source-id", "synthetic-source", "-issuer", "https://unreachable.invalid/realms/test"}
	for _, operation := range []string{"migrate", "validate", "rotate-epoch", "validate"} {
		if err = invoke(t, append(args, "-operation", operation)...); err != nil {
			t.Fatal(operation, err)
		}
	}
}
