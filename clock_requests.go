package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	clockRequestPageSize  = 25
	clockRequestTextLimit = 1000
	clockRequestDiscarded = "discarded_duplicate"
)

const recordedClockRequestDuplicate = `EXISTS (
	SELECT 1 FROM records r
	WHERE r.employee_id = p.employee_id AND r.timestamp = p.timestamp
	  AND r.action = p.action AND r.source IN ('web', 'manual_web')
)`

var (
	errClockRequestNotFound     = errors.New("richiesta di marcatura non trovata")
	errClockRequestReviewed     = errors.New("la richiesta è già stata gestita")
	errClockRequestNotDuplicate = errors.New("la richiesta non corrisponde a una marcatura già registrata")
)

type clockRequest struct {
	ID            int        `json:"id"`
	EmployeeID    int        `json:"employee_id"`
	EmployeeName  string     `json:"employee_name"`
	Timestamp     time.Time  `json:"timestamp"`
	Action        string     `json:"action"`
	StatusCode    int        `json:"status_code"`
	Latitude      *float64   `json:"latitude"`
	Longitude     *float64   `json:"longitude"`
	Status        string     `json:"status"`
	CreatedAt     time.Time  `json:"created_at"`
	ReviewedBy    *int       `json:"reviewed_by"`
	ReviewedAt    *time.Time `json:"reviewed_at"`
	ReviewerName  string     `json:"reviewer_name"`
	Reason        string     `json:"reason"`
	AdminNotes    string     `json:"admin_notes"`
	Justification string     `json:"justification"`
	Duplicate     bool       `json:"duplicate"`
}

type clockRequestUpdate struct {
	ID            int     `json:"id"`
	AdminNotes    *string `json:"admin_notes"`
	Justification *string `json:"justification"`
}

type clockRequestPage struct {
	Requests     []clockRequest `json:"requests"`
	PendingCount int            `json:"pending_count"`
	NextBeforeID int            `json:"next_before_id"`
}

func migrateClockRequests(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`
		CREATE TABLE IF NOT EXISTS pending_validations (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			employee_id INTEGER NOT NULL,
			employee_name TEXT NOT NULL DEFAULT '',
			timestamp DATETIME NOT NULL,
			action TEXT NOT NULL,
			status_code INTEGER NOT NULL DEFAULT 0,
			latitude REAL,
			longitude REAL,
			status TEXT NOT NULL DEFAULT 'pending',
			created_at DATETIME NOT NULL,
			reviewed_by INTEGER,
			reviewed_at DATETIME
		);
		CREATE INDEX IF NOT EXISTS idx_pending_validations_status_id ON pending_validations(status, id DESC);
	`); err != nil {
		return err
	}
	for _, column := range []string{"reason", "admin_notes", "justification", "reviewer_name", "submission_key"} {
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM pragma_table_info('pending_validations') WHERE name = ?)`, column).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		if _, err := tx.Exec(`ALTER TABLE pending_validations ADD COLUMN ` + column + ` TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_pending_validations_submission
		ON pending_validations(employee_id, submission_key) WHERE submission_key <> ''`); err != nil {
		return err
	}
	return tx.Commit()
}

func validClockRequestText(value string) bool {
	return utf8.RuneCountInString(value) <= clockRequestTextLimit
}

func insertClockRequest(request clockRequest, submissionKey string) (status string, created bool, err error) {
	requestTime := request.Timestamp.Format(time.RFC3339)
	err = DB.QueryRow(`INSERT INTO pending_validations
		(employee_id, employee_name, timestamp, action, status_code, latitude, longitude, created_at, reason, submission_key)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(employee_id, submission_key) WHERE submission_key <> '' DO NOTHING
		RETURNING status`,
		request.EmployeeID, request.EmployeeName, requestTime, request.Action, request.StatusCode,
		request.Latitude, request.Longitude, requestTime, request.Reason, submissionKey).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		err = DB.QueryRow(`SELECT status FROM pending_validations WHERE employee_id = ? AND submission_key = ?`,
			request.EmployeeID, submissionKey).Scan(&status)
		return status, false, err
	}
	return status, err == nil, err
}

func listClockRequests(status string, beforeID, limit int) ([]clockRequest, error) {
	query := `SELECT p.id, p.employee_id, p.employee_name, p.timestamp, p.action, p.status_code,
		p.latitude, p.longitude, p.status, p.created_at, p.reviewed_by, p.reviewed_at,
		p.reviewer_name, p.reason, p.admin_notes, p.justification,
		p.status = 'pending' AND ` + recordedClockRequestDuplicate + `
		FROM pending_validations p
		WHERE p.status <> ?`
	args := []any{clockRequestDiscarded}
	if status != "" {
		query += " AND p.status = ?"
		args = append(args, status)
	}
	if beforeID > 0 {
		query += " AND p.id < ?"
		args = append(args, beforeID)
	}
	query += " ORDER BY p.id DESC"
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	}

	rows, err := DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	requests := []clockRequest{}
	for rows.Next() {
		var request clockRequest
		if err := rows.Scan(&request.ID, &request.EmployeeID, &request.EmployeeName, &request.Timestamp, &request.Action, &request.StatusCode,
			&request.Latitude, &request.Longitude, &request.Status, &request.CreatedAt, &request.ReviewedBy, &request.ReviewedAt,
			&request.ReviewerName, &request.Reason, &request.AdminNotes, &request.Justification, &request.Duplicate); err != nil {
			return nil, err
		}
		requests = append(requests, request)
	}
	return requests, rows.Err()
}

func reviewClockRequest(update clockRequestUpdate, adminID int, status string) error {
	tx, err := DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	query := `UPDATE pending_validations AS p
		SET status = ?, reviewed_by = ?, reviewed_at = ?,
		    reviewer_name = COALESCE((SELECT name FROM employees WHERE id = ?), ''),
		    admin_notes = COALESCE(?, admin_notes), justification = COALESCE(?, justification)
		WHERE p.id = ? AND p.status = 'pending'`
	if status == clockRequestDiscarded {
		query += " AND " + recordedClockRequestDuplicate
	}
	query += " RETURNING employee_id, employee_name, timestamp, action, status_code, latitude, longitude"

	var request clockRequest
	err = tx.QueryRow(query,
		status, adminID, time.Now().Format(time.RFC3339), adminID, update.AdminNotes, update.Justification, update.ID).
		Scan(&request.EmployeeID, &request.EmployeeName, &request.Timestamp, &request.Action, &request.StatusCode, &request.Latitude, &request.Longitude)
	if errors.Is(err, sql.ErrNoRows) {
		var currentStatus string
		err := tx.QueryRow(`SELECT status FROM pending_validations WHERE id = ?`, update.ID).Scan(&currentStatus)
		if errors.Is(err, sql.ErrNoRows) {
			return errClockRequestNotFound
		}
		if err != nil {
			return err
		}
		if currentStatus == "pending" {
			return errClockRequestNotDuplicate
		}
		return errClockRequestReviewed
	}
	if err != nil {
		return err
	}

	if status == "approved" {
		if _, err := insertRecordWithDeviceMetaUsing(tx, request.EmployeeID, request.EmployeeName, request.Timestamp, request.Action,
			request.StatusCode, "web", nil, nil, request.Latitude, request.Longitude); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func updateClockRequestNotes(update clockRequestUpdate) error {
	result, err := DB.Exec(`UPDATE pending_validations
		SET admin_notes = COALESCE(?, admin_notes), justification = COALESCE(?, justification)
		WHERE id = ? AND status <> ?`, update.AdminNotes, update.Justification, update.ID, clockRequestDiscarded)
	if err != nil {
		return err
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		return errClockRequestNotFound
	}
	return nil
}

func handlePendingValidations(w http.ResponseWriter, r *http.Request) {
	handleClockRequestList(w, r, false)
}

func handleClockRequests(w http.ResponseWriter, r *http.Request) {
	handleClockRequestList(w, r, true)
}

func handleClockRequestList(w http.ResponseWriter, r *http.Request, paginated bool) {
	if r.Method != http.MethodGet {
		http.Error(w, "Metodo non consentito", http.StatusMethodNotAllowed)
		return
	}
	if _, ok := requireAdminSession(w, r); !ok {
		return
	}

	params := r.URL.Query()
	status := params.Get("status")
	var beforeID, limit int
	if paginated {
		switch status {
		case "", "pending", "approved", "rejected":
		default:
			http.Error(w, "Filtro di stato non valido", http.StatusBadRequest)
			return
		}
		if cursor := params.Get("before_id"); cursor != "" {
			var err error
			beforeID, err = strconv.Atoi(cursor)
			if err != nil || beforeID <= 0 {
				http.Error(w, "Pagina non valida", http.StatusBadRequest)
				return
			}
		}
		limit = clockRequestPageSize + 1
	}
	requests, err := listClockRequests(status, beforeID, limit)
	if err != nil {
		writeClockRequestError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if !paginated {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(requests)
		return
	}

	var pendingCount int
	if err := DB.QueryRow(`SELECT COUNT(*) FROM pending_validations WHERE status = 'pending'`).Scan(&pendingCount); err != nil {
		writeClockRequestError(w, err)
		return
	}
	nextBeforeID := 0
	if len(requests) > clockRequestPageSize {
		requests = requests[:clockRequestPageSize]
		nextBeforeID = requests[len(requests)-1].ID
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(clockRequestPage{
		Requests:     requests,
		PendingCount: pendingCount,
		NextBeforeID: nextBeforeID,
	})
}

func handleApproveValidation(w http.ResponseWriter, r *http.Request) {
	handleClockRequestUpdate(w, r, http.MethodPost, "approved", "Marcatura approvata e registrata")
}

func handleRejectValidation(w http.ResponseWriter, r *http.Request) {
	handleClockRequestUpdate(w, r, http.MethodPost, "rejected", "Marcatura rifiutata")
}

func handleDiscardDuplicateValidation(w http.ResponseWriter, r *http.Request) {
	handleClockRequestUpdate(w, r, http.MethodPost, clockRequestDiscarded, "Richiesta duplicata eliminata")
}

func handleClockRequestNotes(w http.ResponseWriter, r *http.Request) {
	handleClockRequestUpdate(w, r, http.MethodPatch, "", "Annotazioni e giustificativo salvati")
}

func handleClockRequestUpdate(w http.ResponseWriter, r *http.Request, method, status, message string) {
	if r.Method != method {
		http.Error(w, "Metodo non consentito", http.StatusMethodNotAllowed)
		return
	}
	session, ok := requireAdminSession(w, r)
	if !ok {
		return
	}
	var update clockRequestUpdate
	if err := json.NewDecoder(r.Body).Decode(&update); err != nil || update.ID <= 0 {
		http.Error(w, "Richiesta non valida", http.StatusBadRequest)
		return
	}
	for _, field := range []*string{update.AdminNotes, update.Justification} {
		if field == nil {
			continue
		}
		*field = strings.TrimSpace(*field)
		if !validClockRequestText(*field) {
			http.Error(w, fmt.Sprintf("Annotazioni e giustificativo possono avere al massimo %d caratteri ciascuno", clockRequestTextLimit),
				http.StatusBadRequest)
			return
		}
	}

	var err error
	if status == "" {
		err = updateClockRequestNotes(update)
	} else {
		err = reviewClockRequest(update, sessionActorAdminID(session), status)
	}
	if err != nil {
		writeClockRequestError(w, fmt.Errorf("richiesta %d: %w", update.ID, err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": status, "message": message})
}

func writeClockRequestError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errClockRequestNotFound):
		http.Error(w, "Richiesta di marcatura non trovata", http.StatusNotFound)
	case errors.Is(err, errClockRequestReviewed):
		http.Error(w, "La richiesta è già stata gestita", http.StatusConflict)
	case errors.Is(err, errClockRequestNotDuplicate):
		http.Error(w, "La richiesta non corrisponde a una marcatura già registrata", http.StatusConflict)
	case errors.Is(err, ErrDuplicateRecord):
		http.Error(w, "Esiste già una marcatura web o manuale con gli stessi dati", http.StatusConflict)
	default:
		log.Printf("Errore richieste di marcatura: %v", err)
		http.Error(w, "Errore nel database delle richieste di marcatura", http.StatusInternalServerError)
	}
}
