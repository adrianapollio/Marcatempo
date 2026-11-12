package identitylink

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

const userUUID = "5c73e73b-a6fa-42ce-8b72-b01f2bd0e7fd"
const linkUUID = "69bb5f8f-7ae0-4f69-8d43-edab028b4a1b"

func fixture(t *testing.T) (*sql.DB, Scope) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`
		CREATE TABLE people (id INTEGER PRIMARY KEY, person_key TEXT UNIQUE NOT NULL, is_active INTEGER NOT NULL);
		CREATE TABLE employees (id INTEGER PRIMARY KEY, pin TEXT);
		CREATE TABLE records (id INTEGER PRIMARY KEY, employee_id INTEGER, timestamp TEXT);
		CREATE TABLE person_badge_history (id INTEGER PRIMARY KEY, person_id INTEGER, anviz_employee_id INTEGER);
		INSERT INTO people VALUES (7, 'PERSON-A', 1), (8, 'PERSON-B', 1);
		INSERT INTO employees VALUES (42, 'unchanged');
		INSERT INTO records VALUES (100, 42, '2026-10-01T08:00:00Z');
		INSERT INTO person_badge_history VALUES (1, 7, 42);
	`)
	if err != nil {
		t.Fatal(err)
	}
	scope := Scope{Environment: "test", SourceID: "napoli-test", Issuer: "https://issuer.example.test/realms/BRT"}
	return db, scope
}

func decision() Decision {
	return Decision{ERPLinkUUID: linkUUID, AppUserUUID: userUUID, PersonKey: "PERSON-A",
		Version: 1, Status: "CONFIRMED", ConfirmedByAppUserUUID: "5c73e73b-a6fa-42ce-8b72-b01f2bd0e7fe",
		ConfirmedAt: time.Now().UTC().Truncate(time.Second), Reason: "Synthetic owner confirmation"}
}

func TestMigrationAndProjectionPreserveLocalData(t *testing.T) {
	db, scope := fixture(t)
	ctx := context.Background()
	for range 2 {
		if err := Migrate(ctx, db, scope); err != nil {
			t.Fatal(err)
		}
	}
	d := decision()
	if count, err := Apply(ctx, db, scope, Manifest{Scope: scope, Decisions: []Decision{d}}); err != nil || count != 1 {
		t.Fatalf("apply count=%d err=%v", count, err)
	}
	link, err := Lookup(ctx, db, userUUID)
	if err != nil || link.PersonID != 7 || link.PersonKey != "PERSON-A" || link.Version != 1 {
		t.Fatalf("lookup=%+v err=%v", link, err)
	}
	var recordID, employeeID, personID, badgeID int
	var personKey, pin, timestamp string
	if err = db.QueryRow(`SELECT r.id, r.employee_id, r.timestamp, e.pin, p.id, p.person_key, h.anviz_employee_id
		FROM records r JOIN employees e ON e.id=r.employee_id
		JOIN person_badge_history h ON h.anviz_employee_id=e.id JOIN people p ON p.id=h.person_id`).
		Scan(&recordID, &employeeID, &timestamp, &pin, &personID, &personKey, &badgeID); err != nil {
		t.Fatal(err)
	}
	if recordID != 100 || employeeID != 42 || badgeID != 42 || personID != 7 || personKey != "PERSON-A" ||
		pin != "unchanged" || timestamp != "2026-10-01T08:00:00Z" {
		t.Fatal("existing identifiers or attendance changed")
	}
	other := scope
	other.SourceID = "ferrara-test"
	if err = Migrate(ctx, db, other); err == nil {
		t.Fatal("migration accepted another source")
	}
}

func TestVersionedDeliveryRevocationAndNoResurrection(t *testing.T) {
	db, scope := fixture(t)
	ctx := context.Background()
	if err := Migrate(ctx, db, scope); err != nil {
		t.Fatal(err)
	}
	first := decision()
	for i, expected := range []int{1, 0} {
		n, err := Apply(ctx, db, scope, Manifest{Scope: scope, Decisions: []Decision{first}})
		if err != nil || n != expected {
			t.Fatalf("delivery %d: count=%d err=%v", i, n, err)
		}
	}
	revoked := first
	revoked.Version, revoked.Status, revoked.Reason = 2, "REVOKED", "Synthetic correction"
	if _, err := Apply(ctx, db, scope, Manifest{Scope: scope, Decisions: []Decision{revoked}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Lookup(ctx, db, userUUID); !errors.Is(err, ErrUnlinked) {
		t.Fatal("revoked link still available")
	}
	if n, err := Apply(ctx, db, scope, Manifest{Scope: scope, Decisions: []Decision{first}}); err != nil || n != 0 {
		t.Fatalf("stale decision count=%d err=%v", n, err)
	}
	conflict := revoked
	conflict.Status = "CONFIRMED"
	if _, err := Apply(ctx, db, scope, Manifest{Scope: scope, Decisions: []Decision{conflict}}); err == nil {
		t.Fatal("same version with different content accepted")
	}
	var receipts int
	db.QueryRow("SELECT COUNT(*) FROM identity_link_receipts").Scan(&receipts)
	if receipts != 2 {
		t.Fatalf("unexpected receipt count=%d", receipts)
	}
}

func TestConflictingBatchRollsBackAndSourcesAreIndependent(t *testing.T) {
	ctx := context.Background()
	for _, source := range []string{"napoli-test", "ferrara-test"} {
		db, scope := fixture(t)
		scope.SourceID = source
		if err := Migrate(ctx, db, scope); err != nil {
			t.Fatal(err)
		}
		first, conflict := decision(), decision()
		conflict.ERPLinkUUID = "69bb5f8f-7ae0-4f69-8d43-edab028b4a1c"
		conflict.PersonKey = "PERSON-B"
		if _, err := Apply(ctx, db, scope, Manifest{Scope: scope, Decisions: []Decision{first, conflict}}); err == nil {
			t.Fatal("duplicate canonical user in a source accepted")
		}
		var links, receipts int
		db.QueryRow("SELECT COUNT(*) FROM person_identity_links").Scan(&links)
		db.QueryRow("SELECT COUNT(*) FROM identity_link_receipts").Scan(&receipts)
		if links != 0 || receipts != 0 {
			t.Fatal("partially applied batch")
		}
		if _, err := Apply(ctx, db, scope, Manifest{Scope: scope, Decisions: []Decision{first}}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestManifestRejectsUnexpectedOrOversizedInput(t *testing.T) {
	for _, input := range []string{`{"decisions":[],"unexpected":true}`, `{"decisions":[]} {}`,
		`{"environment":"` + strings.Repeat("a", 1024*1024) + `"}`} {
		if _, err := Decode(strings.NewReader(input)); err == nil {
			t.Fatal("invalid manifest accepted")
		}
	}
}
