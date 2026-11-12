package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"marcatempo/internal/onboarding"
	_ "modernc.org/sqlite"
)

func setupPeopleTest(t *testing.T) *onboarding.Service {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE employees(id INTEGER PRIMARY KEY,name TEXT,pin TEXT,is_admin INTEGER DEFAULT 0);
	CREATE TABLE people(id INTEGER PRIMARY KEY,person_key TEXT UNIQUE,display_name TEXT,is_active INTEGER,inactive_at_utc INTEGER,created_at_utc INTEGER,updated_at_utc INTEGER);
	CREATE TABLE person_badge_history(id INTEGER PRIMARY KEY,person_id INTEGER,anviz_employee_id INTEGER,card_serial INTEGER,valid_from_utc INTEGER,valid_to_utc INTEGER,boundary_quality TEXT,reason TEXT,created_by TEXT,created_at_utc INTEGER,voided_at_utc INTEGER,void_reason TEXT);
	CREATE TABLE records(id INTEGER PRIMARY KEY,employee_id INTEGER,timestamp TEXT,action TEXT);
	CREATE TABLE device_raw_records(id INTEGER PRIMARY KEY,employee_id INTEGER,parsed_timestamp TEXT,action TEXT);
	INSERT INTO employees VALUES(10,'Nuova Persona','123456',0),(20,'Prima Persona','654321',1);
	INSERT INTO people VALUES(1,'PERSON-A','Prima Persona',1,NULL,0,0);
	INSERT INTO person_badge_history VALUES(1,1,20,200,0,NULL,'exact','initial','test',0,NULL,NULL);`)
	if err != nil {
		t.Fatal(err)
	}
	if err = onboarding.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	oldDB, oldService, oldSessions := DB, peopleOnboarding, authSessions
	DB = db
	peopleOnboarding = &onboarding.Service{DB: db}
	authSessions = &sessionStore{sessions: map[string]sessionData{}}
	t.Cleanup(func() { DB = oldDB; peopleOnboarding = oldService; authSessions = oldSessions; db.Close() })
	return peopleOnboarding
}
func peopleRequest(t *testing.T, path, method string, body any, role sessionRole, origin string) *httptest.ResponseRecorder {
	t.Helper()
	var encoded []byte
	if body != nil {
		encoded, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, "https://marcatempo.test/api/system/people-onboarding/"+path, bytes.NewReader(encoded))
	r.Header.Set("Content-Type", "application/json")
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if role != "" {
		session, err := authSessions.create(role, 20, "operator")
		if err != nil {
			t.Fatal(err)
		}
		if role != sessionRoleSystem {
			session.LocalPersonKey = "PERSON-A"
			authSessions.mu.Lock()
			authSessions.sessions[session.Token] = session
			authSessions.mu.Unlock()
		}
		r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session.Token})
	}
	w := httptest.NewRecorder()
	handlePeopleOnboarding(w, r)
	return w
}
func TestPeopleHTTPRequiresSystemSessionAndSameOrigin(t *testing.T) {
	setupPeopleTest(t)
	for _, tc := range []struct {
		role     sessionRole
		expected int
	}{{"", 401}, {sessionRoleEmployee, 403}, {sessionRoleAdmin, 403}, {sessionRoleSystem, 200}} {
		w := peopleRequest(t, "candidates", "GET", nil, tc.role, "")
		if w.Code != tc.expected {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
	w := peopleRequest(t, "preview", "POST", map[string]any{}, sessionRoleSystem, "https://foreign.test")
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	w = peopleRequest(t, "candidates?after=bad", "GET", nil, sessionRoleSystem, "")
	if w.Code != 400 {
		t.Fatal(w.Code, w.Body.String())
	}
	w = peopleRequest(t, "preview", "POST", map[string]any{"actor": "forged"}, sessionRoleSystem, "https://marcatempo.test")
	if w.Code != 400 {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestPeopleHTTPPreviewConfirmAndReplay(t *testing.T) {
	s := setupPeopleTest(t)
	page, err := s.Candidates(context.Background(), 0, "Nuova")
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	c := onboarding.Command{EmployeeID: 10, CandidateVersion: page.Items[0].Version, Mode: "new", DisplayName: "Nuova Persona", CardSerial: "100", EffectiveAt: time.Now().Add(-time.Hour).UTC().Truncate(time.Second).Format(time.RFC3339)}
	w := peopleRequest(t, "preview", "POST", c, sessionRoleSystem, "https://marcatempo.test")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var plan onboarding.Plan
	if err = json.Unmarshal(w.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	c = plan.Command
	c.ExpectedPlan = plan.Fingerprint
	for i := 0; i < 2; i++ {
		w = peopleRequest(t, "confirm", "POST", c, sessionRoleSystem, "https://marcatempo.test")
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	var count int
	DB.QueryRow("SELECT COUNT(*) FROM people_onboarding_operations").Scan(&count)
	if count != 1 {
		t.Fatal(count)
	}
	w = peopleRequest(t, "audit", "GET", nil, sessionRoleSystem, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "system_admin:operator") {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestPeopleLocalSessionDoesNotFollowBadgeOwner(t *testing.T) {
	setupPeopleTest(t)
	t.Setenv("BADGE_HISTORY_MODE", "active")
	w := httptest.NewRecorder()
	if err := createEmployeeSession(w, 20); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	r := httptest.NewRequest("GET", "https://marcatempo.test/api/auth/session", nil)
	r.AddCookie(cookie)
	if _, ok := getRequestSession(r); !ok {
		t.Fatal("initial session rejected")
	}
	DB.Exec("UPDATE person_badge_history SET valid_to_utc=? WHERE id=1", time.Now().Unix()-1)
	if VerifyPIN(20, "654321") || VerifyAdminPIN(20, "654321") {
		t.Fatal("closed badge still authorizes local access")
	}
	if _, ok := getRequestSession(r); ok {
		t.Fatal("old badge session survived closure")
	}
}
func TestPeopleStaffParserDiscoversProfileWithoutLoggingPIN(t *testing.T) {
	setupPeopleTest(t)
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	payload := make([]byte, 41)
	payload[0] = 1
	profile := payload[1:]
	profile[4] = 10
	profile[5] = 0x60
	profile[6] = 0xA1
	profile[7] = 0x23
	binary.BigEndian.PutUint32(profile[8:12], 100)
	copy(profile[12:32], []byte("Nuova Persona"))
	packet := make([]byte, 9+len(payload)+2)
	packet[5] = 0xF2
	binary.BigEndian.PutUint16(packet[7:9], uint16(len(payload)))
	copy(packet[9:], payload)
	stats := parseAnvizResponse(packet, "127.0.0.1", 3)
	if stats.Errors != 0 {
		t.Fatal(stats)
	}
	var count int
	DB.QueryRow("SELECT COUNT(*) FROM people_profile_observations WHERE employee_id=10 AND card_serial=100").Scan(&count)
	if count != 1 {
		t.Fatal(count)
	}
	if strings.Contains(logs.String(), "PIN:") || strings.Contains(logs.String(), "041251") {
		t.Fatal("PIN exposed in staff logs")
	}
	truncated := packet[:9+35+2]
	binary.BigEndian.PutUint16(truncated[7:9], 35)
	if parseAnvizResponse(truncated, "127.0.0.1", 3).Errors != 1 {
		t.Fatal("truncated profile accepted")
	}
}
