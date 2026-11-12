package integration

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"
	"marcatempo/internal/identitylink"
	_ "modernc.org/sqlite"
)

const accountA = "5c73e73b-a6fa-42ce-8b72-b01f2bd0e7fd"

var testScope = Scope{Environment: "test", SourceID: "isolated-test", Issuer: "https://synthetic.example/realms/test"}

func fixture(t *testing.T, scope Scope) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+uuid.NewString()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`CREATE TABLE records(id INTEGER PRIMARY KEY,employee_id INTEGER NOT NULL,timestamp TEXT,action TEXT,status_code INTEGER DEFAULT 0,source TEXT,device_id INTEGER,latitude REAL,longitude REAL);
	 CREATE TABLE people(id INTEGER PRIMARY KEY,person_key TEXT UNIQUE,display_name TEXT,is_active INTEGER);
	 CREATE TABLE person_badge_history(id INTEGER PRIMARY KEY,person_id INTEGER,anviz_employee_id INTEGER,valid_from_utc INTEGER,valid_to_utc INTEGER,voided_at_utc INTEGER);
	 CREATE TABLE custom_holidays(id INTEGER PRIMARY KEY,date TEXT,description TEXT);
	 INSERT INTO people VALUES(1,'PERSON-A','Persona A',1),(2,'PERSON-B','Persona B',0),(3,'PERSON-C','Persona senza badge',0);
	 INSERT INTO person_badge_history VALUES
	 (1,1,10,unixepoch('2025-01-01T00:00:00Z'),unixepoch('2026-02-01T00:00:00Z'),NULL),
	 (2,1,20,unixepoch('2026-02-01T00:00:00Z'),NULL,NULL),
	 (3,2,10,unixepoch('2026-02-01T00:00:00Z'),NULL,NULL);
	 INSERT INTO records(id,employee_id,timestamp,action,source,device_id,latitude,longitude) VALUES
	 (1,10,'2026-01-15T08:00:00Z','In','device',1,44,11),
	 (2,20,'2026-02-15T08:00:00+01:00','In','device',2,44,11),
	 (3,10,'2026-02-15T07:30:00Z','Out','device',3,44,11),
	 (4,999,'2026-02-15T09:00:00Z','In','device',NULL,44,11),
	 (5,10,'2024-01-15T08:00:00Z','In','device',1,44,11),
	 (6,20,'2026-02-15T10:00:00Z','out','web',NULL,44,11),
	 (7,20,'2026-02-15T11:00:00Z','UNRECOGNIZED','manual_web',NULL,44,11);
	 INSERT INTO custom_holidays VALUES(1,'2026-01-06','Chiusura di prova');`)
	if err != nil {
		t.Fatal(err)
	}
	if err = Migrate(context.Background(), db, scope); err != nil {
		t.Fatal(err)
	}
	return db
}

type testAuth struct{}

func (testAuth) Authenticate(_ context.Context, raw string) (Principal, error) {
	return Principal{ClientID: raw, Scopes: map[string]bool{"marcatempo.people.read": true, "marcatempo.punches.read": true, "marcatempo.calendar.read": true, "marcatempo.status.read": true}}, nil
}
func handler(t *testing.T, db *sql.DB, scope Scope, auth Authenticator) *Handler {
	t.Helper()
	contract, err := os.ReadFile("../../api/openapi/marcatempo-integration-v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler(context.Background(), db, Config{Scope: scope, CursorKey: []byte("01234567890123456789012345678901"), DeviceIDs: []uint32{1, 2, 3}, SyncEnabled: true, Contract: contract}, auth)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestProjectionSchemaChangeInvalidatesOldSnapshot(t *testing.T) {
	db := fixture(t, testScope)
	h := handler(t, db, testScope, testAuth{})
	base := "/people?pageSize=1"
	first := mustOK(t, h, base)
	cursor := first["nextCursor"].(string)
	scope := identitylink.Scope{Environment: testScope.Environment, SourceID: testScope.SourceID, Issuer: testScope.Issuer}
	if err := identitylink.Migrate(context.Background(), db, scope); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(context.Background(), db, testScope); err != nil {
		t.Fatal(err)
	}
	restarted := handler(t, db, testScope, testAuth{})
	status, body, _ := request(t, restarted, base+"&cursor="+url.QueryEscape(cursor), "reader")
	if status != 409 || body["code"] != "SNAPSHOT_CHANGED" {
		t.Fatal(status, body)
	}
}

func TestOrderingBoundariesContractAndReadOnlyRequests(t *testing.T) {
	db := fixture(t, testScope)
	if _, err := db.Exec("INSERT INTO records(id,employee_id,timestamp,action,source,device_id) VALUES(8,20,'2026-02-15T07:00:00Z','In','device',1)"); err != nil {
		t.Fatal(err)
	}
	h := handler(t, db, testScope, testAuth{})
	before, _ := readMetadata(context.Background(), db, testScope)
	path := "/punches?from=2026-02-15T07:00:00Z&to=2026-02-15T07:30:00Z&pageSize=1"
	first := mustOK(t, h, path)
	second := mustOK(t, h, path+"&cursor="+url.QueryEscape(first["nextCursor"].(string)))
	if first["items"].([]any)[0].(map[string]any)["id"] != "2" || second["items"].([]any)[0].(map[string]any)["id"] != "8" || second["hasMore"] != false {
		t.Fatal("time/id ordering or exclusive endpoint changed", first, second)
	}
	contract := mustOK(t, h, "/openapi.yaml")
	if contract["openapi"] != "3.1.2" {
		t.Fatal(contract)
	}
	paths := contract["paths"].(map[string]any)
	if len(paths) != 7 {
		t.Fatal("contract path count", len(paths))
	}
	for path, operation := range paths {
		get := operation.(map[string]any)["get"].(map[string]any)
		if get["operationId"] == nil || get["x-required-scope"] == nil {
			t.Fatal("incomplete operation", path)
		}
	}
	r := httptest.NewRequest("POST", Prefix+"/punches", nil)
	r.Header.Set("Authorization", "Bearer reader")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 405 || w.Header().Get("Allow") != "GET" {
		t.Fatal("write accepted")
	}
	r = httptest.NewRequest("GET", Prefix+"/people", nil)
	r.AddCookie(&http.Cookie{Name: "marcatempo_session", Value: "synthetic-admin"})
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("cookie authorized integration export")
	}
	after, _ := readMetadata(context.Background(), db, testScope)
	if before.DataRevision != after.DataRevision {
		t.Fatal("read API wrote to dataset")
	}
}
func request(t *testing.T, h http.Handler, path, token string) (int, map[string]any, string) {
	t.Helper()
	r := httptest.NewRequest("GET", Prefix+path, nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Request-Id") == "" {
		t.Fatal("missing private response headers")
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("response %d: %s", w.Code, w.Body.String())
	}
	return w.Code, body, w.Body.String()
}
func mustOK(t *testing.T, h http.Handler, path string) map[string]any {
	t.Helper()
	status, body, raw := request(t, h, path, "reader")
	if status != 200 {
		t.Fatalf("%s: %d %s", path, status, raw)
	}
	return body
}
func punchesPath() string { return "/punches?from=2026-02-15T07:00:00Z&to=2026-02-16T00:00:00Z" }

func TestMigrationPreservesRowsAndTracksExternalChanges(t *testing.T) {
	db := fixture(t, testScope)
	ctx := context.Background()
	var count int
	db.QueryRow("SELECT COUNT(*) FROM records").Scan(&count)
	if count != 7 {
		t.Fatal(count)
	}
	before, err := readMetadata(ctx, db, testScope)
	if err != nil {
		t.Fatal(err)
	}
	if err = Migrate(ctx, db, testScope); err != nil {
		t.Fatal(err)
	}
	after, _ := readMetadata(ctx, db, testScope)
	if before.DatasetEpoch != after.DatasetEpoch || before.DataRevision != after.DataRevision {
		t.Fatal("migration is not idempotent")
	}
	if _, err = db.Exec("UPDATE records SET action='Out' WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	after, _ = readMetadata(ctx, db, testScope)
	if before.DataRevision == after.DataRevision {
		t.Fatal("external change not tracked")
	}
	if _, err = db.Exec("INSERT INTO records(id,employee_id,timestamp,action,source) VALUES(8,20,'invalid','In','device')"); err == nil {
		t.Fatal("invalid timestamp accepted")
	}
	wrong := testScope
	wrong.SourceID = "wrong-source"
	if err = Migrate(ctx, db, wrong); err == nil {
		t.Fatal("scope mismatch accepted")
	}
}

func TestTemporalIdentityDeviceFiltersAndPrivateFields(t *testing.T) {
	db := fixture(t, testScope)
	h := handler(t, db, testScope, testAuth{})
	for _, tc := range []struct{ path, key, state, id string }{
		{"/punches/1", "PERSON-A", "resolved", "10"}, {"/punches/2", "PERSON-A", "resolved", "20"}, {"/punches/3", "PERSON-B", "resolved", "10"}, {"/punches/4", "", "unmanaged", "999"}, {"/punches/5", "", "missing_interval", "10"},
	} {
		body := mustOK(t, h, tc.path)
		item := body["item"].(map[string]any)
		if item["identityState"] != tc.state || item["anvizEmployeeId"] != tc.id {
			t.Fatal(item)
		}
		if tc.key != "" && item["personKey"] != tc.key {
			t.Fatal(item)
		}
		if tc.key == "" && item["personKey"] != nil {
			t.Fatal(item)
		}
		for _, private := range []string{"latitude", "longitude", "pin", "cardSerial", "employeeName", "isAdmin"} {
			if _, exists := item[private]; exists {
				t.Fatal("private field exported", private)
			}
		}
	}
	item := mustOK(t, h, "/punches/2")["item"].(map[string]any)
	if item["occurredAt"] != "2026-02-15T07:00:00Z" {
		t.Fatal("offset not normalized", item)
	}
	for _, tc := range []struct {
		filter string
		count  int
	}{
		{"&deviceIds=3", 1}, {"&deviceIds=2&deviceIds=3", 2}, {"&deviceIds=unknown", 1}, {"&personKeys=PERSON-A", 3}, {"&personKeys=DOES-NOT-EXIST", 0}, {"&source=web", 1},
	} {
		body := mustOK(t, h, punchesPath()+tc.filter)
		if len(body["items"].([]any)) != tc.count {
			t.Fatal(tc, body)
		}
	}
	unknown := mustOK(t, h, "/punches/7")["item"].(map[string]any)
	if unknown["action"] != "unknown" {
		t.Fatal(unknown)
	}
	people := mustOK(t, h, "/people")["items"].([]any)
	if len(people) != 3 {
		t.Fatal("inactive or badgeless people lost", people)
	}
	if len(mustOK(t, h, "/people?active=true")["items"].([]any)) != 1 {
		t.Fatal("active filter")
	}
	if len(mustOK(t, h, "/calendar/closures?fromDate=2026-01-01&toDate=2026-01-31")["items"].([]any)) != 1 {
		t.Fatal("closures")
	}
}

func TestProjectionDeliveryRevocationAndAmbiguousHistory(t *testing.T) {
	db := fixture(t, testScope)
	ctx := context.Background()
	scope := identitylink.Scope{Environment: testScope.Environment, SourceID: testScope.SourceID, Issuer: testScope.Issuer}
	if err := identitylink.Migrate(ctx, db, scope); err != nil {
		t.Fatal(err)
	}
	d := identitylink.Decision{ERPLinkUUID: uuid.NewString(), PersonKey: "PERSON-A", AppUserUUID: accountA, Version: 1, Status: "CONFIRMED", ConfirmedByAppUserUUID: uuid.NewString(), ConfirmedAt: time.Now().UTC(), Reason: "synthetic test"}
	if _, err := identitylink.Apply(ctx, db, scope, identitylink.Manifest{Scope: scope, Decisions: []identitylink.Decision{d}}); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, testScope); err != nil {
		t.Fatal(err)
	}
	h := handler(t, db, testScope, testAuth{})
	item := mustOK(t, h, "/punches/2")["item"].(map[string]any)
	if item["appUserUuid"] != accountA || item["integrationIdentityState"] != "linked" {
		t.Fatal(item)
	}
	d.Status = "REVOKED"
	d.Version = 2
	if _, err := identitylink.Apply(ctx, db, scope, identitylink.Manifest{Scope: scope, Decisions: []identitylink.Decision{d}}); err != nil {
		t.Fatal(err)
	}
	item = mustOK(t, h, "/punches/2")["item"].(map[string]any)
	if item["appUserUuid"] != nil || item["integrationIdentityState"] != "unlinked" {
		t.Fatal(item)
	}
	if _, err := db.Exec("INSERT INTO person_badge_history VALUES(9,2,20,0,NULL,NULL)"); err != nil {
		t.Fatal(err)
	}
	item = mustOK(t, h, "/punches/2")["item"].(map[string]any)
	if item["identityState"] != "ambiguous" || item["personKey"] != nil || item["appUserUuid"] != nil {
		t.Fatal(item)
	}
}

func TestCursorBindingRevisionExpiryAndRestore(t *testing.T) {
	db := fixture(t, testScope)
	h := handler(t, db, testScope, testAuth{})
	base := punchesPath() + "&pageSize=1"
	first := mustOK(t, h, base)
	cursor := first["nextCursor"].(string)
	next := mustOK(t, h, base+"&cursor="+url.QueryEscape(cursor))
	if first["items"].([]any)[0].(map[string]any)["id"] == next["items"].([]any)[0].(map[string]any)["id"] {
		t.Fatal("cursor repeated row")
	}
	for _, tc := range []struct {
		path, token string
		status      int
	}{
		{base + "&cursor=" + url.QueryEscape(cursor), "", 401},
		{base + "&cursor=" + url.QueryEscape(cursor), "different-reader", 400},
		{base + "&deviceIds=3&cursor=" + url.QueryEscape(cursor), "reader", 400},
		{base + "&cursor=" + url.QueryEscape(cursor) + "tampered", "reader", 400},
	} {
		status, _, _ := request(t, h, tc.path, tc.token)
		if status != tc.status {
			t.Fatal(tc, status)
		}
	}
	state, err := h.open(cursor)
	if err != nil {
		t.Fatal(err)
	}
	state.Expires = time.Now().Add(-time.Minute).Unix()
	expired, _ := h.seal(state)
	status, _, _ := request(t, h, base+"&cursor="+url.QueryEscape(expired), "reader")
	if status != 410 {
		t.Fatal(status)
	}
	if _, err = db.Exec("UPDATE records SET action='Out' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	status, body, _ := request(t, h, base+"&cursor="+url.QueryEscape(cursor), "reader")
	if status != 409 || body["code"] != "SNAPSHOT_CHANGED" {
		t.Fatal(status, body)
	}
	if err = RotateEpoch(context.Background(), db, testScope); err != nil {
		t.Fatal(err)
	}
	status, body, _ = request(t, h, base+"&cursor="+url.QueryEscape(cursor), "reader")
	if status != 410 || body["code"] != "DATASET_REPLACED" {
		t.Fatal(status, body)
	}
}

func TestInvalidFiltersNeverBroadenAndStatusNeverClaimsCoverage(t *testing.T) {
	db := fixture(t, testScope)
	h := handler(t, db, testScope, testAuth{})
	for _, path := range []string{"/punches", "/punches?from=2026-01-01T00:00:00Z&to=2026-04-01T00:00:00Z", punchesPath() + "&personKeys=", punchesPath() + "&deviceIds=1,2", punchesPath() + "&deviceIds=3&source=web", punchesPath() + "&pageSize=501", punchesPath() + "&unexpected=true", "/people?active=1", "/people?active=true&active=false", "/people/PERSON-A?cursor=unexpected"} {
		status, _, _ := request(t, h, path, "reader")
		if status != 400 {
			t.Fatal(path, status)
		}
	}
	status, _, _ := request(t, h, "/punches/999", "reader")
	if status != 404 {
		t.Fatal(status)
	}
	body := mustOK(t, h, "/source-status")
	if body["acquisitionCoverage"] != "unknown" || body["identityProjectionAvailable"] != false {
		t.Fatal(body)
	}
	for _, d := range body["devices"].([]any) {
		device := d.(map[string]any)
		if device["lastSuccessfulSyncAt"] != nil || device["lastAttemptAt"] != nil {
			t.Fatal("invented sync watermark", device)
		}
	}
}

func TestHTTPSBearerAuthenticationAndDenials(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "synthetic"))
	if err != nil {
		t.Fatal(err)
	}
	var provider *httptest.Server
	provider = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			json.NewEncoder(w).Encode(map[string]any{"issuer": provider.URL, "jwks_uri": provider.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
		case "/keys":
			json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "synthetic", Algorithm: "RS256", Use: "sig"}}})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(provider.Close)
	scope := testScope
	scope.Issuer = provider.URL
	verifier, err := NewTokenVerifier(context.Background(), scope, "marcatempo-integration", []string{"erp-reader"}, provider.Client())
	if err != nil {
		t.Fatal(err)
	}
	db := fixture(t, scope)
	h := handler(t, db, scope, verifier)
	sign := func(overrides map[string]any) string {
		claims := map[string]any{"iss": provider.URL, "aud": "marcatempo-integration", "azp": "erp-reader", "sub": "synthetic-service-account", "exp": time.Now().Add(time.Minute).Unix(), "scope": "marcatempo.punches.read"}
		for k, v := range overrides {
			claims[k] = v
		}
		data, _ := json.Marshal(claims)
		signed, e := signer.Sign(data)
		if e != nil {
			t.Fatal(e)
		}
		raw, e := signed.CompactSerialize()
		if e != nil {
			t.Fatal(e)
		}
		return raw
	}
	for _, tc := range []struct {
		claims map[string]any
		status int
	}{
		{nil, 200}, {map[string]any{"aud": "wrong-api"}, 401}, {map[string]any{"iss": "https://wrong.example"}, 401}, {map[string]any{"azp": "browser-client"}, 401}, {map[string]any{"exp": time.Now().Add(-time.Minute).Unix()}, 401}, {map[string]any{"nbf": time.Now().Add(30 * time.Second).Unix()}, 401}, {map[string]any{"scope": "marcatempo.people.read"}, 403},
	} {
		status, _, _ := request(t, h, "/punches/2", sign(tc.claims))
		if status != tc.status {
			t.Fatal(tc, status)
		}
	}
	bad := sign(nil)
	parts := strings.Split(bad, ".")
	parts[2] = "invalid-signature"
	status, _, _ := request(t, h, "/punches/2", strings.Join(parts, "."))
	if status != 401 {
		t.Fatal(status)
	}
	untrusted, err := HTTPSClient("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = NewTokenVerifier(context.Background(), scope, "marcatempo-integration", []string{"erp-reader"}, untrusted); err == nil {
		t.Fatal("untrusted TLS certificate accepted")
	}
}
