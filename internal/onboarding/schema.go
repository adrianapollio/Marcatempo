// Package onboarding manages local people and temporal badge assignments.
// It has no dependency on Keycloak or on the ERP identity projection.
package onboarding

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type Service struct{ DB *sql.DB }
type Fault struct {
	Code, Message string
	Status        int
}

func (f *Fault) Error() string      { return f.Message }
func invalid(message string) error  { return &Fault{"INVALID_INPUT", message, 400} }
func conflict(message string) error { return &Fault{"CONFLICT", message, 409} }

var required = []string{
	"SELECT id,name,is_admin FROM employees LIMIT 0",
	"SELECT id,person_key,display_name,is_active,inactive_at_utc,created_at_utc,updated_at_utc FROM people LIMIT 0",
	"SELECT id,person_id,anviz_employee_id,card_serial,valid_from_utc,valid_to_utc,boundary_quality,reason,created_by,created_at_utc,voided_at_utc,void_reason FROM person_badge_history LIMIT 0",
	"SELECT id,employee_id,timestamp FROM records LIMIT 0",
	"SELECT id,employee_id,parsed_timestamp FROM device_raw_records LIMIT 0",
}

const schema = `CREATE TABLE IF NOT EXISTS people_onboarding_metadata(id INTEGER PRIMARY KEY CHECK(id=1),schema_version INTEGER NOT NULL CHECK(schema_version=1));
INSERT INTO people_onboarding_metadata VALUES(1,1) ON CONFLICT(id) DO NOTHING;
CREATE TABLE IF NOT EXISTS people_profile_observations(
 device_id INTEGER NOT NULL, employee_id INTEGER NOT NULL CHECK(employee_id>0),
 display_name TEXT NOT NULL, card_serial INTEGER CHECK(card_serial BETWEEN 1 AND 4294967295),
 first_seen_at INTEGER NOT NULL,last_seen_at INTEGER NOT NULL,version INTEGER NOT NULL CHECK(version>0),
 PRIMARY KEY(device_id,employee_id));
CREATE INDEX IF NOT EXISTS people_observations_employee ON people_profile_observations(employee_id,device_id);
CREATE TABLE IF NOT EXISTS people_onboarding_operations(
 id INTEGER PRIMARY KEY AUTOINCREMENT,operation_id TEXT NOT NULL UNIQUE,
 request_hash TEXT NOT NULL,employee_id INTEGER NOT NULL,person_key TEXT NOT NULL,
 display_name TEXT NOT NULL,observation_hash TEXT NOT NULL,actor TEXT NOT NULL,
 command_json TEXT NOT NULL,before_json TEXT NOT NULL,after_json TEXT NOT NULL,
 result_json TEXT NOT NULL,created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS people_operations_employee ON people_onboarding_operations(employee_id,id);`

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func checkBase(ctx context.Context, q queryer) error {
	for _, statement := range required {
		rows, err := q.QueryContext(ctx, statement)
		if err != nil {
			return fmt.Errorf("verified people/badge schema required: %w", err)
		}
		rows.Close()
	}
	return nil
}
func Migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = checkBase(ctx, tx); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	var version int
	if err = tx.QueryRowContext(ctx, "SELECT schema_version FROM people_onboarding_metadata WHERE id=1").Scan(&version); err != nil || version != 1 {
		return errors.New("unsupported people onboarding schema version")
	}
	return tx.Commit()
}
func Validate(ctx context.Context, db *sql.DB) error {
	if err := checkBase(ctx, db); err != nil {
		return err
	}
	var version int
	if err := db.QueryRowContext(ctx, "SELECT schema_version FROM people_onboarding_metadata WHERE id=1").Scan(&version); err != nil || version != 1 {
		return errors.New("people onboarding schema requires explicit migration")
	}
	for _, statement := range []string{"SELECT device_id,employee_id,display_name,card_serial,first_seen_at,last_seen_at,version FROM people_profile_observations LIMIT 0", "SELECT id,operation_id,request_hash,observation_hash,command_json,before_json,after_json,result_json,actor FROM people_onboarding_operations LIMIT 0"} {
		rows, err := db.QueryContext(ctx, statement)
		if err != nil {
			return err
		}
		rows.Close()
	}
	return nil
}

type Observation struct {
	DeviceID    uint32 `json:"deviceId"`
	EmployeeID  int    `json:"employeeId"`
	DisplayName string `json:"displayName"`
	CardSerial  *int64 `json:"cardSerial"`
	FirstSeenAt int64  `json:"firstSeenAt"`
	LastSeenAt  int64  `json:"lastSeenAt"`
	Version     int64  `json:"version"`
}

// Observe records only an observation. It never guesses the owner or assignment
// start date, and unchanged repeated downloads do not create new identities.
func (s *Service) Observe(ctx context.Context, device uint32, employee int, name string, card uint32) error {
	if employee <= 0 || len(name) > 200 {
		return invalid("Profilo Anviz non valido")
	}
	var serial any
	if card != 0 {
		serial = int64(card)
	}
	now := time.Now().Unix()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO people_profile_observations VALUES(?,?,?,?,?,?,1)
	 ON CONFLICT(device_id,employee_id) DO UPDATE SET
	 version=CASE WHEN display_name IS NOT excluded.display_name OR card_serial IS NOT excluded.card_serial THEN version+1 ELSE version END,
	 display_name=excluded.display_name,card_serial=excluded.card_serial,last_seen_at=excluded.last_seen_at`, device, employee, name, serial, now, now)
	return err
}
