package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"marcatempo/internal/onboarding"
)

var peopleOnboarding *onboarding.Service

func initPeopleOnboarding() error {
	peopleOnboarding = nil
	switch strings.ToLower(strings.TrimSpace(os.Getenv("PEOPLE_ONBOARDING_ENABLED"))) {
	case "", "false", "0":
		return nil
	case "true", "1":
	default:
		return errors.New("PEOPLE_ONBOARDING_ENABLED must be true or false")
	}
	if !badgeHistoryActive() {
		return errors.New("people onboarding requires verified BADGE_HISTORY_MODE=active")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := onboarding.Validate(ctx, DB); err != nil {
		return err
	}
	peopleOnboarding = &onboarding.Service{DB: DB}
	return nil
}
func observePeopleProfile(device uint32, employee int, name string, card uint32) error {
	if peopleOnboarding == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return peopleOnboarding.Observe(ctx, device, employee, name, card)
}
func peopleJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
func peopleError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "urn:marcatempo:people:" + strings.ToLower(code), "title": message, "status": status, "service": "marcatempo", "code": code})
}
func handlePeopleOnboarding(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	session, ok := requireSystemSession(w, r)
	if !ok {
		return
	}
	if peopleOnboarding == nil {
		peopleError(w, 503, "ONBOARDING_DISABLED", "Gestione persone non attiva: preparare lo schema e abilitare la funzione")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	path := strings.TrimPrefix(r.URL.Path, "/api/system/people-onboarding/")
	expected := "GET"
	if path == "preview" || path == "confirm" {
		expected = "POST"
	}
	if path != "candidates" && path != "people" && path != "audit" && path != "preview" && path != "confirm" {
		peopleError(w, 404, "NOT_FOUND", "Risorsa non trovata")
		return
	}
	if r.Method != expected {
		w.Header().Set("Allow", expected)
		peopleError(w, 405, "METHOD_NOT_ALLOWED", "Metodo non consentito")
		return
	}
	var result any
	var err error
	if r.Method == "GET" {
		values, e := url.ParseQuery(r.URL.RawQuery)
		if e != nil || len(r.URL.RawQuery) > 2048 {
			peopleError(w, 400, "INVALID_QUERY", "Ricerca non valida")
			return
		}
		allowed := map[string]bool{"q": true}
		if path == "candidates" {
			allowed["after"] = true
		}
		if path == "audit" {
			allowed = map[string]bool{"employeeId": true, "before": true}
		}
		for key, v := range values {
			if !allowed[key] || len(v) != 1 {
				peopleError(w, 400, "INVALID_QUERY", "Parametro non valido")
				return
			}
		}
		parseNumber := func(key string) (int64, error) {
			raw := values.Get(key)
			if raw == "" {
				return 0, nil
			}
			n, e := strconv.ParseInt(raw, 10, 64)
			if e != nil || n < 0 {
				return 0, &onboarding.Fault{Code: "INVALID_QUERY", Message: "Parametro numerico non valido", Status: 400}
			}
			return n, nil
		}
		switch path {
		case "candidates":
			after, e := parseNumber("after")
			if e != nil {
				err = e
				break
			}
			result, err = peopleOnboarding.Candidates(ctx, int(after), values.Get("q"))
		case "people":
			var items []onboarding.Person
			var more bool
			items, more, err = peopleOnboarding.People(ctx, values.Get("q"))
			result = map[string]any{"items": items, "hasMore": more}
		case "audit":
			employee, e1 := parseNumber("employeeId")
			before, e2 := parseNumber("before")
			if e1 != nil || e2 != nil {
				err = &onboarding.Fault{Code: "INVALID_QUERY", Message: "Ricerca operazioni non valida", Status: 400}
				break
			}
			items, e := peopleOnboarding.Audit(ctx, int(employee), before)
			err = e
			result = map[string]any{"items": items}
		}
	} else {
		origin, e := url.Parse(r.Header.Get("Origin"))
		scheme := "http"
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			scheme = "https"
		}
		if e != nil || origin.Scheme != scheme || !strings.EqualFold(origin.Host, r.Host) || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" || (origin.Path != "" && origin.Path != "/") {
			peopleError(w, 403, "INVALID_ORIGIN", "Origine della richiesta non valida")
			return
		}
		mediaType, _, mediaError := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mediaError != nil || mediaType != "application/json" {
			peopleError(w, 415, "JSON_REQUIRED", "Richiesta JSON necessaria")
			return
		}
		var command onboarding.Command
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&command) != nil || decoder.Decode(new(any)) != io.EOF {
			peopleError(w, 400, "INVALID_INPUT", "Richiesta non valida")
			return
		}
		if path == "preview" {
			result, err = peopleOnboarding.Preview(ctx, command)
		} else {
			var applied onboarding.Result
			applied, err = peopleOnboarding.Apply(ctx, command, "system_admin:"+session.Username)
			result = applied
			if err == nil {
				affected := map[int]bool{}
				for _, id := range applied.AffectedEmployeeIDs {
					affected[id] = true
				}
				authSessions.mu.Lock()
				for token, s := range authSessions.sessions {
					if s.Role != sessionRoleSystem && affected[s.EmployeeID] {
						delete(authSessions.sessions, token)
					}
				}
				authSessions.mu.Unlock()
			}
		}
	}
	if err != nil {
		var fault *onboarding.Fault
		if errors.As(err, &fault) {
			peopleError(w, fault.Status, fault.Code, fault.Message)
		} else {
			log.Printf("People onboarding operation failed path=%s", path)
			peopleError(w, 503, "ONBOARDING_UNAVAILABLE", "Operazione non completata. Ricaricare i dati; per una conferma con esito incerto riprovare la stessa operazione")
		}
		return
	}
	peopleJSON(w, result)
}

// Local sessions are bound to their person when this feature is enabled. An
// old badge or an existing session cannot silently follow a change of owner.
func localPeopleBinding(employeeID int) (string, bool) {
	if peopleOnboarding == nil {
		return "", true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	now := time.Now().Unix()
	var history, matches int
	var key sql.NullString
	err := DB.QueryRowContext(ctx, `SELECT
	 (SELECT COUNT(*) FROM person_badge_history WHERE anviz_employee_id=? AND voided_at_utc IS NULL),
	 (SELECT COUNT(*) FROM person_badge_history h WHERE h.anviz_employee_id=? AND h.voided_at_utc IS NULL AND h.valid_from_utc<=? AND (h.valid_to_utc IS NULL OR h.valid_to_utc>?)),
	 (SELECT MAX(p.person_key) FROM person_badge_history h JOIN people p ON p.id=h.person_id WHERE h.anviz_employee_id=? AND h.voided_at_utc IS NULL AND h.valid_from_utc<=? AND (h.valid_to_utc IS NULL OR h.valid_to_utc>?) AND p.is_active=1)`, employeeID, employeeID, now, now, employeeID, now, now).Scan(&history, &matches, &key)
	if err != nil {
		return "", false
	}
	if history == 0 {
		return "", true
	}
	if matches != 1 || !key.Valid {
		return "", false
	}
	return key.String, true
}
