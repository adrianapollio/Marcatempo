package onboarding

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

type Command struct {
	EmployeeID       int    `json:"employeeId"`
	CandidateVersion string `json:"candidateVersion"`
	Mode             string `json:"mode"`
	PersonKey        string `json:"personKey"`
	DisplayName      string `json:"displayName"`
	CardSerial       string `json:"cardSerial"`
	EffectiveAt      string `json:"effectiveAt"`
	Reactivate       bool   `json:"reactivate"`
	Note             string `json:"note"`
	OperationID      string `json:"operationId"`
	ExpectedPlan     string `json:"expectedPlan"`
}
type Plan struct {
	Command          Command      `json:"command"`
	Person           Person       `json:"person"`
	EmployeeName     string       `json:"employeeName"`
	CreatePerson     bool         `json:"createPerson"`
	ReactivatePerson bool         `json:"reactivatePerson"`
	Close            []Assignment `json:"close"`
	Keep             *Assignment  `json:"keep"`
	AffectedIDs      []int        `json:"affectedEmployeeIds"`
	AffectedRecords  int64        `json:"affectedRecords"`
	AffectedRaw      int64        `json:"affectedRawRecords"`
	RevokeAdminIDs   []int        `json:"revokeAdminIds"`
	Warnings         []string     `json:"warnings"`
	Fingerprint      string       `json:"fingerprint"`
	ObservationHash  string       `json:"-"`
	effective        int64
	card             int64
	reason           string
}
type Result struct {
	OperationID         string `json:"operationId"`
	PersonKey           string `json:"personKey"`
	DisplayName         string `json:"displayName"`
	EmployeeID          int    `json:"employeeId"`
	CreatedPerson       bool   `json:"createdPerson"`
	Reactivated         bool   `json:"reactivated"`
	CreatedAssignment   bool   `json:"createdAssignment"`
	ClosedAssignments   int    `json:"closedAssignments"`
	RevokedAdminIDs     []int  `json:"revokedAdminIds"`
	AffectedEmployeeIDs []int  `json:"affectedEmployeeIds"`
}

func normalize(c Command) (Command, int64, time.Time, error) {
	c.DisplayName = strings.TrimSpace(c.DisplayName)
	c.PersonKey = strings.TrimSpace(c.PersonKey)
	c.Note = strings.TrimSpace(c.Note)
	if c.EmployeeID <= 0 || len(c.CandidateVersion) != 64 || len(c.Note) > 500 {
		return c, 0, time.Time{}, invalid("Profilo o richiesta non validi")
	}
	if c.Mode != "new" && c.Mode != "existing" {
		return c, 0, time.Time{}, invalid("Scegliere nuova persona oppure persona esistente")
	}
	if c.Mode == "new" && (c.PersonKey != "" || c.Reactivate || c.DisplayName == "" || len(c.DisplayName) > 160 || !utf8.ValidString(c.DisplayName) || strings.EqualFold(c.DisplayName, "Senza Nome") || strings.HasPrefix(strings.ToLower(c.DisplayName), "nome vuoto")) {
		return c, 0, time.Time{}, invalid("Inserire il nome della nuova persona")
	}
	if c.Mode == "existing" && (c.PersonKey == "" || len(c.PersonKey) > 128 || c.DisplayName != "") {
		return c, 0, time.Time{}, invalid("Selezionare una persona esistente")
	}
	card, err := cardValue(c.CardSerial)
	if err != nil {
		return c, 0, time.Time{}, err
	}
	effective, err := time.Parse(time.RFC3339, c.EffectiveAt)
	if err != nil || effective.Nanosecond() != 0 || effective.Unix() < 0 || effective.After(time.Now().Add(5*time.Minute)) {
		return c, 0, time.Time{}, invalid("Inserire una data effettiva valida, con secondi e fuso, non futura")
	}
	rome, _ := time.LoadLocation("Europe/Rome")
	_, offset := effective.Zone()
	_, expected := effective.In(rome).Zone()
	if offset != 0 && offset != expected {
		return c, 0, time.Time{}, invalid("L'orario e il fuso non corrispondono a Europe/Rome; verificare il cambio ora")
	}
	c.EffectiveAt = effective.UTC().Format(time.RFC3339)
	return c, card, effective, nil
}
func build(ctx context.Context, q queryer, c Command) (Plan, error) {
	p := Plan{Close: []Assignment{}, AffectedIDs: []int{}, RevokeAdminIDs: []int{}, Warnings: []string{}}
	var effective time.Time
	var err error
	c, p.card, effective, err = normalize(c)
	if err != nil {
		return p, err
	}
	p.effective = effective.Unix()
	if _, err = uuid.Parse(c.OperationID); err != nil {
		return p, invalid("Operazione non valida: ripetere l'anteprima")
	}
	observed, err := candidate(ctx, q, c.EmployeeID)
	if err != nil {
		return p, err
	}
	if observed.Version != c.CandidateVersion {
		return p, conflict("Il profilo o lo storico sono cambiati: ricaricare e ripetere l'anteprima")
	}
	if observed.ConflictingProfiles {
		return p, conflict("I terminali riportano badge discordanti per questo ID. Allineare i profili e ripetere la sincronizzazione utenti")
	}
	if observed.CardSerial != nil && *observed.CardSerial != p.card {
		return p, conflict("Il seriale non corrisponde al profilo Anviz rilevato")
	}
	p.EmployeeName = observed.DisplayName
	p.ObservationHash = observed.ObservationHash
	if c.Mode == "new" {
		p.CreatePerson = true
		p.Person = Person{PersonKey: "person-" + c.OperationID, DisplayName: c.DisplayName, Active: true}
		var names int
		if err = q.QueryRowContext(ctx, "SELECT COUNT(*) FROM people WHERE lower(trim(display_name))=lower(?)", c.DisplayName).Scan(&names); err != nil {
			return p, err
		}
		if names > 0 {
			p.Warnings = append(p.Warnings, "Esistono persone con lo stesso nome: verificare che si tratti davvero di una nuova persona")
		}
	} else {
		if err = q.QueryRowContext(ctx, "SELECT id,person_key,display_name,is_active FROM people WHERE person_key=?", c.PersonKey).Scan(&p.Person.ID, &p.Person.PersonKey, &p.Person.DisplayName, &p.Person.Active); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return p, invalid("Persona non trovata")
			}
			return p, err
		}
		if !p.Person.Active {
			if !c.Reactivate {
				return p, conflict("La persona è inattiva: confermare esplicitamente la riattivazione")
			}
			p.ReactivatePerson = true
			p.Warnings = append(p.Warnings, "La persona selezionata verrà riattivata")
		}
	}
	where := `h.voided_at_utc IS NULL AND (h.valid_to_utc IS NULL OR h.valid_to_utc>?) AND (h.anviz_employee_id=? OR h.card_serial=?`
	args := []any{p.effective, c.EmployeeID, p.card}
	if p.Person.ID > 0 {
		where += " OR h.person_id=?"
		args = append(args, p.Person.ID)
	}
	where += ")"
	assignments, err := readAssignments(ctx, q, where, args...)
	if err != nil {
		return p, err
	}
	affected := map[int]bool{c.EmployeeID: true}
	revoke := map[int]bool{}
	p.reason = "initial"
	for _, a := range assignments {
		same := p.Person.ID > 0 && a.PersonID == p.Person.ID && a.EmployeeID == c.EmployeeID && a.CardSerial == p.card
		if same && a.From <= p.effective && a.To == nil {
			if p.Keep != nil {
				return p, conflict("Assegnazioni duplicate: verificare lo storico prima di procedere")
			}
			copy := a
			p.Keep = &copy
			continue
		}
		if a.From >= p.effective {
			return p, conflict("Esiste un'assegnazione futura o con lo stesso inizio: verificare la data effettiva")
		}
		p.Close = append(p.Close, a)
		affected[a.EmployeeID] = true
		if a.PersonKey != p.Person.PersonKey {
			revoke[a.EmployeeID] = true
			p.reason = "reassigned"
		} else if p.reason != "reassigned" {
			p.reason = "replacement"
		}
	}
	p.AffectedIDs = sortedIDs(affected)
	for _, id := range sortedIDs(revoke) {
		var admin bool
		err = q.QueryRowContext(ctx, "SELECT is_admin FROM employees WHERE id=?", id).Scan(&admin)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return p, err
		}
		if admin {
			p.RevokeAdminIDs = append(p.RevokeAdminIDs, id)
		}
	}
	if len(p.RevokeAdminIDs) > 0 {
		p.Warnings = append(p.Warnings, "I privilegi HR sugli ID trasferiti a una persona diversa verranno revocati; potranno essere riassegnati da Gestione Admin HR")
	}
	if p.Keep != nil && len(p.Close) == 0 && !p.ReactivatePerson {
		p.reason = "correction"
	}
	if p.Keep == nil || len(p.Close) > 0 {
		params := argsFor(p.AffectedIDs)
		params = append(params, p.effective)
		if err = q.QueryRowContext(ctx, "SELECT COUNT(*) FROM records WHERE employee_id IN ("+marks(len(p.AffectedIDs))+") AND CAST(strftime('%s',timestamp) AS INTEGER)>=?", params...).Scan(&p.AffectedRecords); err != nil {
			return p, err
		}
		if err = q.QueryRowContext(ctx, "SELECT COUNT(*) FROM device_raw_records WHERE employee_id IN ("+marks(len(p.AffectedIDs))+") AND CAST(strftime('%s',parsed_timestamp) AS INTEGER)>=?", params...).Scan(&p.AffectedRaw); err != nil {
			return p, err
		}
	}
	if p.AffectedRecords > 0 {
		p.Warnings = append(p.Warnings, "La data scelta cambia l'attribuzione delle marcature da quel momento: i record originali restano conservati")
	}
	if observed.CardSerial == nil {
		p.Warnings = append(p.Warnings, "Il seriale è stato inserito dall'operatore: verificarlo sul badge o sul terminale")
	}
	c.ExpectedPlan = ""
	p.Command = c
	p.Fingerprint = digest(struct {
		Command      Command
		Candidate    string
		Person       Person
		Close        []Assignment
		Keep         *Assignment
		Records, Raw int64
		Revoke       []int
	}{c, observed.Version, p.Person, p.Close, p.Keep, p.AffectedRecords, p.AffectedRaw, p.RevokeAdminIDs})
	return p, nil
}
func (s *Service) Preview(ctx context.Context, c Command) (Plan, error) {
	if c.OperationID != "" || c.ExpectedPlan != "" {
		return Plan{}, invalid("Ripetere l'anteprima senza identificativi precedenti")
	}
	c.OperationID = uuid.NewString()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Plan{}, err
	}
	defer tx.Rollback()
	p, err := build(ctx, tx, c)
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}
func (s *Service) Apply(ctx context.Context, c Command, actor string) (Result, error) {
	var result Result
	if actor == "" || len(actor) > 200 {
		return result, invalid("Operatore non valido")
	}
	if len(c.ExpectedPlan) != 64 {
		return result, invalid("È necessaria un'anteprima valida")
	}
	normalized, _, _, err := normalize(c)
	if err != nil {
		return result, err
	}
	hash := digest(struct {
		Command Command
		Actor   string
	}{normalized, actor})
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	// Acquire the SQLite writer reservation before reading the preview state.
	// This also serializes requests from other processes using the same file.
	if _, err = tx.ExecContext(ctx, "UPDATE people_onboarding_metadata SET schema_version=schema_version WHERE id=1"); err != nil {
		return result, err
	}
	var previousHash, previousJSON string
	err = tx.QueryRowContext(ctx, "SELECT request_hash,result_json FROM people_onboarding_operations WHERE operation_id=?", c.OperationID).Scan(&previousHash, &previousJSON)
	if err == nil {
		if previousHash != hash {
			return result, conflict("Identificativo di operazione già utilizzato con dati diversi")
		}
		if err = json.Unmarshal([]byte(previousJSON), &result); err != nil {
			return result, err
		}
		return result, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	p, err := build(ctx, tx, c)
	if err != nil {
		return result, err
	}
	if p.Fingerprint != c.ExpectedPlan {
		return result, conflict("I dati sono cambiati dopo l'anteprima: verificare nuovamente l'operazione")
	}
	now := time.Now().Unix()
	personID := p.Person.ID
	if p.CreatePerson {
		res, e := tx.ExecContext(ctx, "INSERT INTO people(person_key,display_name,is_active,inactive_at_utc,created_at_utc,updated_at_utc) VALUES(?,?,1,NULL,?,?)", p.Person.PersonKey, p.Person.DisplayName, now, now)
		if e != nil {
			return result, e
		}
		personID, err = res.LastInsertId()
		if err != nil {
			return result, err
		}
	}
	if p.ReactivatePerson {
		if _, err = tx.ExecContext(ctx, "UPDATE people SET is_active=1,inactive_at_utc=NULL,updated_at_utc=? WHERE id=?", now, personID); err != nil {
			return result, err
		}
	}
	for _, a := range p.Close {
		res, e := tx.ExecContext(ctx, "UPDATE person_badge_history SET valid_to_utc=? WHERE id=? AND voided_at_utc IS NULL AND valid_from_utc<? AND (valid_to_utc IS NULL OR valid_to_utc>?)", p.effective, a.ID, p.effective, p.effective)
		if e != nil {
			return result, e
		}
		n, e := res.RowsAffected()
		if e != nil || n != 1 {
			return result, conflict("L'assegnazione è cambiata durante la conferma")
		}
	}
	created := p.Keep == nil
	if created {
		_, err = tx.ExecContext(ctx, `INSERT INTO person_badge_history(person_id,anviz_employee_id,card_serial,valid_from_utc,valid_to_utc,boundary_quality,reason,created_by,created_at_utc,voided_at_utc,void_reason)
	 VALUES(?,?,?,?,NULL,'exact',?,?,?,NULL,NULL)`, personID, c.EmployeeID, p.card, p.effective, p.reason, actor, now)
		if err != nil {
			return result, err
		}
	}
	for _, id := range p.RevokeAdminIDs {
		if _, err = tx.ExecContext(ctx, "UPDATE employees SET is_admin=0 WHERE id=?", id); err != nil {
			return result, err
		}
	}
	result = Result{OperationID: c.OperationID, PersonKey: p.Person.PersonKey, DisplayName: p.Person.DisplayName, EmployeeID: c.EmployeeID, CreatedPerson: p.CreatePerson, Reactivated: p.ReactivatePerson, CreatedAssignment: created, ClosedAssignments: len(p.Close), RevokedAdminIDs: p.RevokeAdminIDs, AffectedEmployeeIDs: p.AffectedIDs}
	commandJSON, _ := json.Marshal(normalized)
	beforeJSON, _ := json.Marshal(p)
	resultJSON, _ := json.Marshal(result)
	after, err := readAssignments(ctx, tx, "h.anviz_employee_id IN ("+marks(len(p.AffectedIDs))+")", argsFor(p.AffectedIDs)...)
	if err != nil {
		return result, err
	}
	afterJSON, _ := json.Marshal(after)
	_, err = tx.ExecContext(ctx, `INSERT INTO people_onboarding_operations(operation_id,request_hash,employee_id,person_key,display_name,observation_hash,actor,command_json,before_json,after_json,result_json,created_at)
	 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, c.OperationID, hash, c.EmployeeID, p.Person.PersonKey, p.Person.DisplayName, p.ObservationHash, actor, string(commandJSON), string(beforeJSON), string(afterJSON), string(resultJSON), now)
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}
