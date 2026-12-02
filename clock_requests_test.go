package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func setupClockRequestTest(t *testing.T) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "attendance.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	oldDB, oldSessions, oldOnboarding := DB, authSessions, peopleOnboarding
	DB = db
	authSessions = &sessionStore{sessions: make(map[string]sessionData)}
	peopleOnboarding = nil
	t.Cleanup(func() {
		DB, authSessions, peopleOnboarding = oldDB, oldSessions, oldOnboarding
		db.Close()
	})
	_, err = db.Exec(`CREATE TABLE employees (id INTEGER PRIMARY KEY, name TEXT, pin TEXT, is_admin INTEGER);
		CREATE TABLE pending_validations (
			id INTEGER PRIMARY KEY AUTOINCREMENT, employee_id INTEGER NOT NULL, employee_name TEXT NOT NULL DEFAULT '',
			timestamp DATETIME NOT NULL, action TEXT NOT NULL, status_code INTEGER NOT NULL DEFAULT 0,
			latitude REAL, longitude REAL, status TEXT NOT NULL DEFAULT 'pending',
			created_at DATETIME NOT NULL, reviewed_by INTEGER, reviewed_at DATETIME
		);
		CREATE TABLE records (
			id INTEGER PRIMARY KEY, employee_id INTEGER, employee_name TEXT, timestamp DATETIME, action TEXT,
			status_code INTEGER, source TEXT, device_id INTEGER, raw_device_timestamp INTEGER, latitude REAL, longitude REAL
		);
		CREATE UNIQUE INDEX idx_records_web_unique ON records(employee_id, timestamp, action)
			WHERE source IN ('web', 'manual_web');
		INSERT INTO employees VALUES (1, 'Dipendente di prova', '1234', 0), (2, 'Admin di prova', '4567', 1);
		INSERT INTO pending_validations (id, employee_id, employee_name, timestamp, action, status, created_at, reviewed_by, reviewed_at)
			VALUES (1, 1, 'Dipendente di prova', '2026-02-10T09:30:00+01:00', 'U_trasf', 'rejected',
				'2026-02-10T09:30:00+01:00', 2, '2026-02-10T10:30:00+01:00');`)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migrateClockRequests(db); err != nil {
			t.Fatal(err)
		}
	}
}

func callClockRequest(t *testing.T, handler http.HandlerFunc, method, url, body string, role sessionRole, code int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	if role != "" {
		employeeID := 1
		if role == sessionRoleAdmin {
			employeeID = 2
		}
		session, err := authSessions.create(role, employeeID, "")
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session.Token})
	}
	res := httptest.NewRecorder()
	handler(res, req)
	if res.Code != code {
		t.Fatalf("%s %s: got %d (%s), want %d", method, url, res.Code, res.Body, code)
	}
	return res
}

func TestClockRequestWorkflow(t *testing.T) {
	setupClockRequestTest(t)
	const listURL = "/api/admin/clock-requests"
	const notesURL = "/api/admin/clock-request-notes"
	const approveURL = "/api/admin/approve-validation"
	const clockURL = "/api/clock"

	callClockRequest(t, handleClockRequests, http.MethodGet, listURL, "", "", http.StatusUnauthorized)
	callClockRequest(t, handleClockRequests, http.MethodGet, listURL, "", sessionRoleEmployee, http.StatusForbidden)
	callClockRequest(t, handleClock, http.MethodPost, clockURL, `{"employeeId":1,"pin":"1234","action":"R_trasf"}`, "", http.StatusBadRequest)
	callClockRequest(t, handleClock, http.MethodPost, clockURL,
		`{"employeeId":1,"pin":"1234","action":"fine_pausa","reason":"  Orologio guasto  "}`, "", http.StatusCreated)
	callClockRequest(t, handleClockRequestNotes, http.MethodPatch, notesURL, `{"id":2,"admin_notes":"Verificato"}`,
		sessionRoleEmployee, http.StatusForbidden)
	callClockRequest(t, handleClockRequestNotes, http.MethodPatch, notesURL, `{"id":2,"admin_notes":"Verificato"}`,
		sessionRoleAdmin, http.StatusOK)
	callClockRequest(t, handleApproveValidation, http.MethodPost, approveURL, `{"id":2,"justification":"Guasto confermato","adminId":999}`,
		sessionRoleAdmin, http.StatusOK)
	callClockRequest(t, handleRejectValidation, http.MethodPost, "/api/admin/reject-validation", `{"id":2}`,
		sessionRoleSystem, http.StatusConflict)
	callClockRequest(t, handleClockRequestNotes, http.MethodPatch, notesURL, `{"id":2,"admin_notes":""}`,
		sessionRoleAdmin, http.StatusOK)
	if _, err := DB.Exec(`UPDATE employees SET name = 'Nuovo titolare del badge' WHERE id = 2`); err != nil {
		t.Fatal(err)
	}

	res := callClockRequest(t, handleClockRequests, http.MethodGet, listURL, "", sessionRoleAdmin, http.StatusOK)
	var page clockRequestPage
	if err := json.Unmarshal(res.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Requests) != 2 || page.PendingCount != 0 {
		t.Fatalf("unexpected page: %+v", page)
	}
	approved, legacy := page.Requests[0], page.Requests[1]
	if approved.Status != "approved" || approved.Reason != "Orologio guasto" || approved.AdminNotes != "" ||
		approved.Justification != "Guasto confermato" || approved.ReviewedBy == nil || *approved.ReviewedBy != 2 ||
		approved.ReviewedAt == nil || approved.ReviewerName != "Admin di prova" || approved.StatusCode != 1 {
		t.Fatalf("unexpected approved request: %+v", approved)
	}
	if legacy.Status != "rejected" || legacy.Action != "U_trasf" || legacy.Reason != "" || legacy.Justification != "" ||
		legacy.ReviewedBy == nil || *legacy.ReviewedBy != 2 || legacy.ReviewerName != "" {
		t.Fatalf("legacy request changed: %+v", legacy)
	}
	var count int
	if err := DB.QueryRow(`SELECT COUNT(*) FROM records WHERE source='web' AND action='fine_pausa'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("approved attendance count = %d, err = %v", count, err)
	}
}

func TestClockRequestRetryReusesSubmission(t *testing.T) {
	setupClockRequestTest(t)
	const clockURL = "/api/clock"
	const body = `{"employeeId":1,"pin":"1234","action":"entrata","reason":"Prima richiesta","submissionKey":"f75a0a76460e4fe69e656904378ce49d"}`
	callClockRequest(t, handleClock, http.MethodPost, clockURL, body, "", http.StatusCreated)
	callClockRequest(t, handleClock, http.MethodPost, clockURL, body, "", http.StatusOK)

	pending, err := listClockRequests("pending", 0, 0)
	if err != nil || len(pending) != 1 || pending[0].ID != 2 || pending[0].Reason != "Prima richiesta" {
		t.Fatalf("unexpected requests after retry: %+v, %v", pending, err)
	}

	callClockRequest(t, handleApproveValidation, http.MethodPost, "/api/admin/approve-validation",
		`{"id":2}`, sessionRoleAdmin, http.StatusOK)
	response := callClockRequest(t, handleClock, http.MethodPost, clockURL, body, "", http.StatusOK)
	var confirmation struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &confirmation); err != nil || confirmation.Status != "approved" {
		t.Fatalf("unexpected confirmation after approval: %s, %v", response.Body, err)
	}

	otherEmployee := strings.Replace(body, `"employeeId":1,"pin":"1234"`, `"employeeId":2,"pin":"4567"`, 1)
	callClockRequest(t, handleClock, http.MethodPost, clockURL, otherEmployee, "", http.StatusCreated)
	pending, err = listClockRequests("pending", 0, 0)
	if err != nil || len(pending) != 1 || pending[0].EmployeeID != 2 {
		t.Fatalf("unexpected employee requests after retry: %+v, %v", pending, err)
	}
}

func TestClockRequestApprovalRollsBackOnDuplicate(t *testing.T) {
	setupClockRequestTest(t)
	_, err := DB.Exec(`INSERT INTO pending_validations (id, employee_id, timestamp, action, created_at, justification)
			VALUES (2, 1, '2026-02-10T09:30:00+01:00', 'entrata', '2026-02-10T09:30:00+01:00', 'Bozza');
		INSERT INTO records (employee_id, timestamp, action, source)
			SELECT employee_id, timestamp, action, 'manual_web' FROM pending_validations WHERE id = 2;`)
	if err != nil {
		t.Fatal(err)
	}
	callClockRequest(t, handleApproveValidation, http.MethodPost, "/api/admin/approve-validation",
		`{"id":2,"justification":"Confermato"}`, sessionRoleSystem, http.StatusConflict)
	pending, err := listClockRequests("pending", 0, 0)
	if err != nil || len(pending) != 1 || pending[0].ReviewedAt != nil || pending[0].Justification != "Bozza" {
		t.Fatalf("approval failure changed the pending request: %+v, %v", pending, err)
	}
	callClockRequest(t, handleRejectValidation, http.MethodPost, "/api/admin/reject-validation",
		`{"id":2}`, sessionRoleSystem, http.StatusOK)
	rejected, err := listClockRequests("rejected", 0, 0)
	if err != nil || len(rejected) != 2 || rejected[0].ID != 2 || rejected[0].Justification != "Bozza" {
		t.Fatalf("rejection did not preserve the notes: %+v, %v", rejected, err)
	}
}

func TestClockRequestDiscardsOnlyPendingDuplicates(t *testing.T) {
	setupClockRequestTest(t)
	_, err := DB.Exec(`INSERT INTO pending_validations (id, employee_id, timestamp, action, created_at, reason)
		VALUES (2, 1, '2026-02-10T09:30:00+01:00', 'entrata', '2026-02-10T09:30:00+01:00', 'Marcatura già inserita'),
		       (3, 1, '2026-02-10T09:35:00+01:00', 'entrata', '2026-02-10T09:35:00+01:00', '');
		INSERT INTO records (employee_id, timestamp, action, source)
		SELECT employee_id, timestamp, action, 'manual_web' FROM pending_validations WHERE id = 2;`)
	if err != nil {
		t.Fatal(err)
	}

	pending, err := listClockRequests("pending", 0, 0)
	if err != nil || len(pending) != 2 || pending[0].Duplicate || !pending[1].Duplicate {
		t.Fatalf("unexpected duplicate flags: %+v, %v", pending, err)
	}

	const discardURL = "/api/admin/discard-duplicate-validation"
	callClockRequest(t, handleDiscardDuplicateValidation, http.MethodPost, discardURL, `{"id":2}`,
		sessionRoleEmployee, http.StatusForbidden)
	callClockRequest(t, handleDiscardDuplicateValidation, http.MethodPost, discardURL, `{"id":1}`,
		sessionRoleAdmin, http.StatusConflict)
	callClockRequest(t, handleDiscardDuplicateValidation, http.MethodPost, discardURL, `{"id":3}`,
		sessionRoleAdmin, http.StatusConflict)
	callClockRequest(t, handleDiscardDuplicateValidation, http.MethodPost, discardURL, `{"id":2,"admin_notes":"Duplicato verificato"}`,
		sessionRoleAdmin, http.StatusOK)
	callClockRequest(t, handleDiscardDuplicateValidation, http.MethodPost, discardURL, `{"id":2}`,
		sessionRoleAdmin, http.StatusConflict)

	res := callClockRequest(t, handleClockRequests, http.MethodGet, "/api/admin/clock-requests", "", sessionRoleAdmin, http.StatusOK)
	var page clockRequestPage
	if err := json.Unmarshal(res.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Requests) != 2 || page.Requests[0].ID != 3 || page.Requests[1].ID != 1 || page.PendingCount != 1 {
		t.Fatalf("unexpected page after discard: %+v", page)
	}

	var status, reviewer, notes, reason string
	if err := DB.QueryRow(`SELECT status, reviewer_name, admin_notes, reason FROM pending_validations WHERE id = 2`).
		Scan(&status, &reviewer, &notes, &reason); err != nil {
		t.Fatal(err)
	}
	if status != clockRequestDiscarded || reviewer != "Admin di prova" || notes != "Duplicato verificato" ||
		reason != "Marcatura già inserita" {
		t.Fatalf("unexpected discarded request: %q, %q, %q, %q", status, reviewer, notes, reason)
	}

	var count int
	if err := DB.QueryRow(`SELECT COUNT(*) FROM records WHERE source = 'manual_web'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("registered attendance count = %d, err = %v", count, err)
	}
}
