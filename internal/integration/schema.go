// Package integration implements the opt-in, read-only ERP API. Migrations are
// explicit operator actions; serving requests never creates or rewrites data.
package integration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type Scope struct{ Environment, SourceID, Issuer string }

var baseQueries = []string{
	"SELECT id,employee_id,timestamp,action,status_code,source,device_id FROM records LIMIT 0",
	"SELECT id,person_key,display_name,is_active FROM people LIMIT 0",
	"SELECT id,person_id,anviz_employee_id,valid_from_utc,valid_to_utc,voided_at_utc FROM person_badge_history LIMIT 0",
	"SELECT id,date,description FROM custom_holidays LIMIT 0",
}

// Migrate adds only export metadata, indexes and revision/validation triggers.
// Existing identifiers, badge assignments and attendance rows are preserved.
func Migrate(ctx context.Context, db *sql.DB, scope Scope) error {
	if err := validateScopeConfig(scope); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range baseQueries {
		rows, e := tx.QueryContext(ctx, q)
		if e != nil {
			return fmt.Errorf("required source schema unavailable: %w", e)
		}
		rows.Close()
	}
	rows, err := tx.QueryContext(ctx, "SELECT timestamp,source FROM records")
	if err != nil {
		return err
	}
	for rows.Next() {
		var stamp, source string
		if err = rows.Scan(&stamp, &source); err != nil {
			break
		}
		t, e := time.Parse(time.RFC3339, stamp)
		if e != nil || t.Nanosecond() != 0 || !validSource(source) {
			err = errors.New("source contains invalid timestamps, precision or record types; reconcile on a copy first")
			break
		}
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS integration_metadata (
	 id INTEGER PRIMARY KEY CHECK(id=1), schema_version INTEGER NOT NULL CHECK(schema_version=1),
	 environment TEXT NOT NULL, source_id TEXT NOT NULL, issuer TEXT NOT NULL,
	 dataset_epoch TEXT NOT NULL, data_revision INTEGER NOT NULL CHECK(data_revision>0));`)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO integration_metadata VALUES(1,1,?,?,?,?,1) ON CONFLICT(id) DO NOTHING`, scope.Environment, scope.SourceID, scope.Issuer, uuid.NewString())
	if err != nil {
		return err
	}
	if _, err = readMetadata(ctx, tx, scope); err != nil {
		return err
	}
	linked, err := projectionAvailable(ctx, tx, scope)
	if err != nil {
		return err
	}
	// The index compares instants, including legacy RFC3339 values with offsets.
	_, err = tx.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS integration_records_time ON records(CAST(strftime('%s',timestamp) AS INTEGER),id);
	 CREATE INDEX IF NOT EXISTS integration_badge_lookup ON person_badge_history(anviz_employee_id,valid_from_utc,valid_to_utc) WHERE voided_at_utc IS NULL;
	 CREATE TRIGGER IF NOT EXISTS integration_records_validate_insert BEFORE INSERT ON records
	 WHEN strftime('%s',NEW.timestamp) IS NULL OR NEW.source NOT IN ('device','web','manual_web')
	 BEGIN SELECT RAISE(ABORT,'invalid integration record timestamp or source'); END;
	 CREATE TRIGGER IF NOT EXISTS integration_records_validate_update BEFORE UPDATE OF timestamp,source ON records
	 WHEN strftime('%s',NEW.timestamp) IS NULL OR NEW.source NOT IN ('device','web','manual_web')
	 BEGIN SELECT RAISE(ABORT,'invalid integration record timestamp or source'); END;`)
	if err != nil {
		return err
	}
	tables := []string{"records", "people", "person_badge_history", "custom_holidays"}
	if linked {
		tables = append(tables, "person_identity_links")
	}
	addedTriggers := false
	for _, table := range tables {
		for _, event := range []string{"INSERT", "UPDATE", "DELETE"} {
			var existing int
			name := fmt.Sprintf("integration_revision_%s_%s", table, event)
			if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name=?", name).Scan(&existing); err != nil {
				return err
			}
			addedTriggers = addedTriggers || existing == 0
			// Only fixed identifiers from this package are interpolated.
			q := fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS integration_revision_%s_%s AFTER %s ON %s BEGIN UPDATE integration_metadata SET data_revision=data_revision+1 WHERE id=1; END;`, table, event, event, table)
			if _, err = tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}
	}
	// Adding identity projection tracking (or repairing a missing trigger) changes
	// the export contract of an existing snapshot and must invalidate old cursors.
	if addedTriggers {
		if _, err = tx.ExecContext(ctx, "UPDATE integration_metadata SET data_revision=data_revision+1 WHERE id=1"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func projectionAvailable(ctx context.Context, q queryer, scope Scope) (bool, error) {
	var count int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('identity_link_metadata','person_identity_links','identity_link_receipts')`).Scan(&count); err != nil {
		return false, err
	}
	if count == 0 {
		return false, nil
	}
	if count != 3 {
		return false, errors.New("incomplete identity projection")
	}
	var actual Scope
	var version int
	if err := q.QueryRowContext(ctx, "SELECT schema_version,environment,source_id,issuer FROM identity_link_metadata WHERE id=1").Scan(&version, &actual.Environment, &actual.SourceID, &actual.Issuer); err != nil {
		return false, err
	}
	if actual != scope || version != 1 {
		return false, errors.New("identity projection scope mismatch")
	}
	// Export may be enabled before identity delivery; incomplete attribution is
	// returned explicitly and must not prevent consulting inactive people.
	return true, nil
}

func Validate(ctx context.Context, db *sql.DB, scope Scope) error {
	if err := validateScopeConfig(scope); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = readMetadata(ctx, tx, scope); err != nil {
		return err
	}
	for _, q := range baseQueries {
		rows, e := tx.QueryContext(ctx, q)
		if e != nil {
			return e
		}
		rows.Close()
	}
	linked, err := projectionAvailable(ctx, tx, scope)
	if err != nil {
		return err
	}
	tables := []string{"records", "people", "person_badge_history", "custom_holidays"}
	if linked {
		tables = append(tables, "person_identity_links")
	}
	for _, name := range []string{"integration_records_time", "integration_badge_lookup", "integration_records_validate_insert", "integration_records_validate_update"} {
		var count int
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE name=? AND type IN ('index','trigger')", name).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			return errors.New("integration indexes or validation triggers require explicit migration")
		}
	}
	for _, table := range tables {
		for _, event := range []string{"INSERT", "UPDATE", "DELETE"} {
			var n int
			name := fmt.Sprintf("integration_revision_%s_%s", table, event)
			if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name=?", name).Scan(&n); err != nil {
				return err
			}
			if n != 1 {
				return errors.New("integration revision triggers require explicit migration")
			}
		}
	}
	return tx.Commit()
}

// RotateEpoch invalidates cursors/cache after a restore. It does not touch data.
func RotateEpoch(ctx context.Context, db *sql.DB, scope Scope) error {
	if err := Validate(ctx, db, scope); err != nil {
		return err
	}
	result, err := db.ExecContext(ctx, "UPDATE integration_metadata SET dataset_epoch=?,data_revision=data_revision+1 WHERE id=1 AND environment=? AND source_id=? AND issuer=?", uuid.NewString(), scope.Environment, scope.SourceID, scope.Issuer)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("integration scope changed")
	}
	return nil
}
