package onboarding

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"marcatempo/internal/integration"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

func fixture(t *testing.T) *Service {
	t.Helper()
	return fixtureAt(t, "file:"+uuid.NewString()+"?mode=memory&cache=shared&_pragma=busy_timeout(5000)")
}
func fixtureAt(t *testing.T, dsn string) *Service {
	t.Helper()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`CREATE TABLE employees(id INTEGER PRIMARY KEY,name TEXT,pin TEXT,is_admin INTEGER NOT NULL DEFAULT 0);
	 CREATE TABLE people(id INTEGER PRIMARY KEY,person_key TEXT UNIQUE NOT NULL,display_name TEXT NOT NULL,is_active INTEGER NOT NULL,inactive_at_utc INTEGER,created_at_utc INTEGER NOT NULL,updated_at_utc INTEGER NOT NULL);
	 CREATE TABLE person_badge_history(id INTEGER PRIMARY KEY,person_id INTEGER NOT NULL,anviz_employee_id INTEGER NOT NULL,card_serial INTEGER NOT NULL,valid_from_utc INTEGER NOT NULL,valid_to_utc INTEGER,boundary_quality TEXT NOT NULL,reason TEXT NOT NULL,created_by TEXT NOT NULL,created_at_utc INTEGER NOT NULL,voided_at_utc INTEGER,void_reason TEXT);
	 CREATE UNIQUE INDEX employee_open ON person_badge_history(anviz_employee_id) WHERE valid_to_utc IS NULL AND voided_at_utc IS NULL;
	 CREATE UNIQUE INDEX card_open ON person_badge_history(card_serial) WHERE valid_to_utc IS NULL AND voided_at_utc IS NULL;
	 CREATE TABLE records(id INTEGER PRIMARY KEY,employee_id INTEGER,timestamp TEXT,action TEXT);
	 CREATE TABLE device_raw_records(id INTEGER PRIMARY KEY,employee_id INTEGER,parsed_timestamp TEXT,action TEXT);
	 INSERT INTO employees VALUES(10,'Carla','test-only-pin',0),(20,'Alice','test-only-pin',0),(30,'Carla','test-only-pin',1),(40,'Storico','',0),(50,'Inattiva','',0);
	 INSERT INTO people VALUES(1,'PERSON-A','Alice',1,NULL,0,0),(2,'PERSON-B','Bob',1,NULL,0,0),(3,'PERSON-C','Storico',0,1,0,0),(4,'PERSON-D','Inattiva',0,1,0,0);
	 INSERT INTO person_badge_history VALUES(1,1,20,200,1735689600,NULL,'exact','initial','fixture',0,NULL,NULL),(2,2,30,300,1735689600,NULL,'exact','initial','fixture',0,NULL,NULL),(3,3,40,400,0,1,'exact','initial','fixture',0,NULL,NULL),(4,4,50,500,1735689600,NULL,'exact','initial','fixture',0,NULL,NULL);
	 INSERT INTO records VALUES(1,20,'2025-01-15T08:00:00Z','In'),(2,10,'2026-11-02T08:00:00Z','In'),(3,30,'2026-11-02T08:00:00Z','In');
	 INSERT INTO device_raw_records SELECT id,employee_id,timestamp,action FROM records;`)
	if err != nil {
		t.Fatal(err)
	}
	if err = Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if err = Validate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return &Service{DB: db}
}
func getCandidate(t *testing.T, s *Service, id int) Candidate {
	t.Helper()
	c, e := candidate(context.Background(), s.DB, id)
	if e != nil {
		t.Fatal(e)
	}
	return c
}
func newCommand(t *testing.T, s *Service, id int, card string) Command {
	t.Helper()
	return Command{EmployeeID: id, CandidateVersion: getCandidate(t, s, id).Version, Mode: "new", DisplayName: "Carla", CardSerial: card, EffectiveAt: "2026-11-01T08:00:00+01:00"}
}
func preview(t *testing.T, s *Service, c Command) Command {
	t.Helper()
	p, e := s.Preview(context.Background(), c)
	if e != nil {
		t.Fatal(e)
	}
	c = p.Command
	c.ExpectedPlan = p.Fingerprint
	return c
}
func faultStatus(err error) int {
	var fault *Fault
	if errors.As(err, &fault) {
		return fault.Status
	}
	return 0
}
func rowsSnapshot(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, e := db.Query("SELECT id,employee_id,timestamp,action FROM records UNION ALL SELECT id,employee_id,parsed_timestamp,action FROM device_raw_records ORDER BY id")
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	values := []any{}
	for rows.Next() {
		var id, employee int
		var stamp, action string
		if e = rows.Scan(&id, &employee, &stamp, &action); e != nil {
			t.Fatal(e)
		}
		values = append(values, []any{id, employee, stamp, action})
	}
	encoded, _ := json.Marshal(values)
	return string(encoded)
}

func TestDiscoveryIsIdempotentAndNeverCreatesPeople(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if e := s.Observe(ctx, 3, 10, "Carla", 100); e != nil {
			t.Fatal(e)
		}
	}
	c := getCandidate(t, s, 10)
	if len(c.Observations) != 1 || c.Observations[0].Version != 1 || c.CardSerial == nil || *c.CardSerial != 100 {
		t.Fatal(c)
	}
	var count int
	s.DB.QueryRow("SELECT COUNT(*) FROM people").Scan(&count)
	if count != 4 {
		t.Fatal("observation guessed identity")
	}
	version := c.Version
	s.Observe(ctx, 3, 10, "Carla nuova", 100)
	if getCandidate(t, s, 10).Version == version {
		t.Fatal("profile change not tracked")
	}
	page, e := s.Candidates(ctx, 0, "")
	if e != nil {
		t.Fatal(e)
	}
	for _, item := range page.Items {
		if item.EmployeeID == 40 {
			t.Fatal("retired identity treated as a new hire")
		}
	}
	if getCandidate(t, s, 50).Status != "inactive_person" {
		t.Fatal("inactive current owner hidden")
	}
}
func TestNewPersonGeneratedOnceAndAttendancePreserved(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	s.Observe(ctx, 3, 10, "Carla", 100)
	before := rowsSnapshot(t, s.DB)
	c := preview(t, s, newCommand(t, s, 10, "100"))
	first, e := s.Apply(ctx, c, "system_admin:operator")
	if e != nil {
		t.Fatal(e)
	}
	again, e := s.Apply(ctx, c, "system_admin:operator")
	if e != nil {
		t.Fatal(e)
	}
	if first.PersonKey != again.PersonKey || !first.CreatedPerson || !first.CreatedAssignment {
		t.Fatal(first, again)
	}
	if _, e = uuid.Parse(first.PersonKey[len("person-"):]); e != nil {
		t.Fatal(first)
	}
	if before != rowsSnapshot(t, s.DB) {
		t.Fatal("attendance was rewritten")
	}
	var people, operations int
	s.DB.QueryRow("SELECT COUNT(*) FROM people").Scan(&people)
	s.DB.QueryRow("SELECT COUNT(*) FROM people_onboarding_operations").Scan(&operations)
	if people != 5 || operations != 1 {
		t.Fatal(people, operations)
	}
	page, e := s.Candidates(ctx, 0, "Carla")
	if e != nil {
		t.Fatal(e)
	}
	for _, item := range page.Items {
		if item.EmployeeID == 10 {
			t.Fatal("registered person still pending")
		}
	}
	c.Note = "different retry"
	if _, e = s.Apply(ctx, c, "system_admin:operator"); faultStatus(e) != 409 {
		t.Fatal("operation replay accepted new input", e)
	}
}
func TestReplacementKeepsPersonAndClosesOnlyPreviousAssignment(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	s.Observe(ctx, 3, 10, "Carla", 100)
	before := rowsSnapshot(t, s.DB)
	c := newCommand(t, s, 10, "100")
	c.Mode = "existing"
	c.DisplayName = ""
	c.PersonKey = "PERSON-A"
	p, e := s.Preview(ctx, c)
	if e != nil {
		t.Fatal(e)
	}
	if len(p.Close) != 1 || p.Close[0].EmployeeID != 20 || p.CreatePerson {
		t.Fatal(p)
	}
	c = p.Command
	c.ExpectedPlan = p.Fingerprint
	result, e := s.Apply(ctx, c, "system_admin:operator")
	if e != nil {
		t.Fatal(e)
	}
	if result.PersonKey != "PERSON-A" || result.ClosedAssignments != 1 || result.CreatedPerson {
		t.Fatal(result)
	}
	var end int64
	s.DB.QueryRow("SELECT valid_to_utc FROM person_badge_history WHERE id=1").Scan(&end)
	if end != p.effective {
		t.Fatal(end)
	}
	if rowsSnapshot(t, s.DB) != before {
		t.Fatal("replacement rewrote records")
	}
}
func TestReuseRevokesHardwareAdminAndPreservesOldOwner(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	s.Observe(ctx, 3, 30, "Carla", 300)
	c := preview(t, s, newCommand(t, s, 30, "300"))
	result, e := s.Apply(ctx, c, "system_admin:operator")
	if e != nil {
		t.Fatal(e)
	}
	if len(result.RevokedAdminIDs) != 1 || result.RevokedAdminIDs[0] != 30 {
		t.Fatal(result)
	}
	var oldKey string
	var admin bool
	s.DB.QueryRow("SELECT person_key FROM people WHERE id=2").Scan(&oldKey)
	s.DB.QueryRow("SELECT is_admin FROM employees WHERE id=30").Scan(&admin)
	if oldKey != "PERSON-B" || admin {
		t.Fatal(oldKey, admin)
	}
	var before, after string
	s.DB.QueryRow("SELECT p.person_key FROM person_badge_history h JOIN people p ON p.id=h.person_id WHERE h.anviz_employee_id=30 AND h.valid_from_utc<=? AND h.valid_to_utc>?", 1736000000, 1736000000).Scan(&before)
	s.DB.QueryRow("SELECT p.person_key FROM person_badge_history h JOIN people p ON p.id=h.person_id WHERE h.anviz_employee_id=30 AND h.valid_to_utc IS NULL").Scan(&after)
	if before != "PERSON-B" || after != result.PersonKey {
		t.Fatal(before, after)
	}
}
func TestStalePreviewAndConflictingDevicesAreRejected(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	s.Observe(ctx, 1, 10, "Carla", 100)
	c := newCommand(t, s, 10, "100")
	ready := preview(t, s, c)
	s.Observe(ctx, 3, 10, "Carla", 101)
	if _, e := s.Apply(ctx, ready, "system_admin:operator"); faultStatus(e) != 409 {
		t.Fatal(e)
	}
	c.CandidateVersion = getCandidate(t, s, 10).Version
	if _, e := s.Preview(ctx, c); faultStatus(e) != 409 {
		t.Fatal("conflicting profiles accepted", e)
	}
	s.Observe(ctx, 3, 10, "Carla", 100)
	c.CandidateVersion = getCandidate(t, s, 10).Version
	ready = preview(t, s, c)
	s.DB.Exec("UPDATE people SET display_name='Changed target' WHERE id=1") // unrelated people must not invalidate this command
	if _, e := s.Apply(ctx, ready, "system_admin:operator"); e != nil {
		t.Fatal(e)
	}
}
func TestReactivationFutureConflictsAndDSTValidation(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	c := newCommand(t, s, 10, "100")
	c.Mode = "existing"
	c.DisplayName = ""
	c.PersonKey = "PERSON-D"
	if _, e := s.Preview(ctx, c); faultStatus(e) != 409 {
		t.Fatal(e)
	}
	c.Reactivate = true
	ready := preview(t, s, c)
	result, e := s.Apply(ctx, ready, "system_admin:operator")
	if e != nil || !result.Reactivated {
		t.Fatal(result, e)
	}
	for _, stamp := range []string{"2026-03-29T02:30:00+01:00", "2026-01-15T08:00:00+02:00", "invalid"} {
		c := newCommand(t, s, 30, "300")
		c.EffectiveAt = stamp
		if _, e = s.Preview(ctx, c); faultStatus(e) != 400 {
			t.Fatal(stamp, e)
		}
	}
	c = newCommand(t, s, 30, "300")
	c.EffectiveAt = "2024-01-01T00:00:00Z"
	if _, e = s.Preview(ctx, c); faultStatus(e) != 409 {
		t.Fatal("future historical assignment overwritten", e)
	}
}
func TestAuditFailureRollsBackEntireOperation(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	c := preview(t, s, newCommand(t, s, 10, "100"))
	before := rowsSnapshot(t, s.DB)
	s.DB.Exec("CREATE TRIGGER fail_audit BEFORE INSERT ON people_onboarding_operations BEGIN SELECT RAISE(ABORT,'synthetic audit failure');END")
	if _, e := s.Apply(ctx, c, "system_admin:operator"); e == nil {
		t.Fatal("audit failure ignored")
	}
	var count int
	s.DB.QueryRow("SELECT COUNT(*) FROM people").Scan(&count)
	if count != 4 || rowsSnapshot(t, s.DB) != before {
		t.Fatal("partial write committed")
	}
}
func TestConcurrentConfirmationCreatesOneIdentity(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	c := preview(t, s, newCommand(t, s, 10, "100"))
	var wg sync.WaitGroup
	errors := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, e := s.Apply(ctx, c, "system_admin:operator"); errors <- e }()
	}
	wg.Wait()
	close(errors)
	for e := range errors {
		if e != nil {
			t.Fatal(e)
		}
	}
	var count int
	s.DB.QueryRow("SELECT COUNT(*) FROM people_onboarding_operations").Scan(&count)
	if count != 1 {
		t.Fatal(count)
	}
}

func TestConcurrentDifferentPreviewsAcrossConnectionsCannotDuplicatePerson(t *testing.T) {
	dsn := filepath.ToSlash(filepath.Join(t.TempDir(), "concurrency.db")) + "?_pragma=busy_timeout(5000)"
	s := fixtureAt(t, dsn)
	otherDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer otherDB.Close()
	otherDB.SetMaxOpenConns(1)
	other := &Service{DB: otherDB}
	commands := []Command{preview(t, s, newCommand(t, s, 10, "100")), preview(t, other, newCommand(t, other, 10, "100"))}
	services := []*Service{s, other}
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := range services {
		go func(i int) {
			<-start
			_, e := services[i].Apply(context.Background(), commands[i], "system_admin:operator")
			results <- e
		}(i)
	}
	close(start)
	success, stale := 0, 0
	for range services {
		e := <-results
		if e == nil {
			success++
		} else if faultStatus(e) == 409 {
			stale++
		} else {
			t.Fatal(e)
		}
	}
	var people, receipts int
	if err = s.DB.QueryRow("SELECT (SELECT COUNT(*) FROM people),(SELECT COUNT(*) FROM people_onboarding_operations)").Scan(&people, &receipts); err != nil || success != 1 || stale != 1 || people != 5 || receipts != 1 {
		t.Fatalf("concurrent previews: success=%d stale=%d people=%d receipts=%d err=%v", success, stale, people, receipts, err)
	}
}

func TestOnboardingInvalidatesIntegrationRevisionOnlyOnCommittedChanges(t *testing.T) {
	s := fixture(t)
	_, err := s.DB.Exec(`ALTER TABLE records ADD COLUMN status_code INTEGER DEFAULT 0;
ALTER TABLE records ADD COLUMN source TEXT DEFAULT 'device';
ALTER TABLE records ADD COLUMN device_id INTEGER;
CREATE TABLE custom_holidays(id INTEGER PRIMARY KEY,date TEXT,description TEXT);`)
	if err != nil {
		t.Fatal(err)
	}
	if err = integration.Migrate(context.Background(), s.DB, integration.Scope{Environment: "test", SourceID: "synthetic", Issuer: "https://unreachable.invalid/realms/test"}); err != nil {
		t.Fatal(err)
	}
	revision := func() int {
		var n int
		if e := s.DB.QueryRow("SELECT data_revision FROM integration_metadata WHERE id=1").Scan(&n); e != nil {
			t.Fatal(e)
		}
		return n
	}
	before := revision()
	if err = s.Observe(context.Background(), 3, 10, "Carla", 100); err != nil {
		t.Fatal(err)
	}
	c := preview(t, s, newCommand(t, s, 10, "100"))
	if revision() != before {
		t.Fatal("observation or preview changed exported data revision")
	}
	if _, err = s.Apply(context.Background(), c, "system_admin:operator"); err != nil {
		t.Fatal(err)
	}
	after := revision()
	if after <= before {
		t.Fatal("new person and assignment did not invalidate integration cursors")
	}
	if _, err = s.Apply(context.Background(), c, "system_admin:operator"); err != nil || revision() != after {
		t.Fatal("idempotent retry changed exported data", err)
	}
}
