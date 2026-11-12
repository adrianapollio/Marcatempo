// Package identitylink stores a local projection of confirmed ERP identity
// decisions. It never creates people, assigns badges, or rewrites attendance.
package identitylink

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
)

var ErrUnlinked = errors.New("identity is not linked")

type Scope struct {
	Environment string `json:"environment"`
	SourceID    string `json:"sourceId"`
	Issuer      string `json:"issuer"`
}

type Decision struct {
	ERPLinkUUID            string    `json:"erpLinkUuid"`
	PersonKey              string    `json:"personKey"`
	AppUserUUID            string    `json:"appUserUuid"`
	Version                int64     `json:"version"`
	Status                 string    `json:"status"`
	ConfirmedByAppUserUUID string    `json:"confirmedByAppUserUuid"`
	ConfirmedAt            time.Time `json:"confirmedAt"`
	Reason                 string    `json:"reason"`
}

type Manifest struct {
	Scope
	Decisions []Decision `json:"decisions"`
}

type Link struct {
	PersonID    int64
	PersonKey   string
	AppUserUUID string
	ERPLinkUUID string
	Version     int64
}

// Migrate is called only by the dedicated operator command, never at startup.
// Existing tables and identifiers are left untouched.
func Migrate(ctx context.Context, db *sql.DB, scope Scope) error {
	if scope.Environment == "" || scope.SourceID == "" || scope.Issuer == "" {
		return errors.New("environment, sourceId and issuer are required")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='people'").Scan(&exists); err != nil || exists != 1 {
		return errors.New("verified people and badge history schema is required before identity links")
	}
	_, err = tx.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS identity_link_metadata (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			schema_version INTEGER NOT NULL CHECK (schema_version = 1),
			environment TEXT NOT NULL,
			source_id TEXT NOT NULL,
			issuer TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS person_identity_links (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			person_id INTEGER NOT NULL REFERENCES people(id),
			app_user_uuid TEXT NOT NULL,
			erp_link_uuid TEXT NOT NULL UNIQUE,
			erp_link_version INTEGER NOT NULL CHECK (erp_link_version > 0),
			status TEXT NOT NULL CHECK (status IN ('CONFIRMED', 'REVOKED')),
			confirmed_by_app_user_uuid TEXT NOT NULL,
			confirmed_at TEXT NOT NULL,
			reason TEXT NOT NULL,
			synchronized_at TEXT NOT NULL
		);
		CREATE UNIQUE INDEX IF NOT EXISTS idx_identity_link_person_confirmed
			ON person_identity_links(person_id) WHERE status = 'CONFIRMED';
		CREATE UNIQUE INDEX IF NOT EXISTS idx_identity_link_user_confirmed
			ON person_identity_links(app_user_uuid) WHERE status = 'CONFIRMED';
		CREATE TABLE IF NOT EXISTS identity_link_receipts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			erp_link_uuid TEXT NOT NULL,
			erp_link_version INTEGER NOT NULL,
			previous_decision TEXT,
			applied_decision TEXT NOT NULL,
			applied_at TEXT NOT NULL,
			UNIQUE(erp_link_uuid, erp_link_version)
		);
	`)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO identity_link_metadata
		(id, schema_version, environment, source_id, issuer) VALUES (1, 1, ?, ?, ?)
		ON CONFLICT(id) DO NOTHING`, scope.Environment, scope.SourceID, scope.Issuer)
	if err != nil {
		return err
	}
	if err = validateScope(ctx, tx, scope); err != nil {
		return err
	}
	return tx.Commit()
}

type rowQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func validateScope(ctx context.Context, db rowQueryer, scope Scope) error {
	var actual Scope
	var version int
	err := db.QueryRowContext(ctx, "SELECT schema_version, environment, source_id, issuer FROM identity_link_metadata WHERE id=1").
		Scan(&version, &actual.Environment, &actual.SourceID, &actual.Issuer)
	if err != nil {
		return fmt.Errorf("identity projection schema not available: %w", err)
	}
	if version != 1 || actual != scope {
		return errors.New("identity projection does not belong to this environment, source and issuer")
	}
	return nil
}

func Validate(ctx context.Context, db *sql.DB, scope Scope) error {
	if err := validateScope(ctx, db, scope); err != nil {
		return err
	}
	var tables int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table'
		AND name IN ('people', 'person_badge_history', 'person_identity_links', 'identity_link_receipts')`).Scan(&tables); err != nil {
		return err
	}
	if tables != 4 {
		return errors.New("identity projection or badge schema is incomplete")
	}
	return nil
}

func Decode(r io.Reader) (Manifest, error) {
	var manifest Manifest
	reader := &io.LimitedReader{R: r, N: 1024*1024 + 1}
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return manifest, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF || reader.N <= 0 {
		return manifest, errors.New("manifest must be one JSON document of at most 1 MiB")
	}
	if len(manifest.Decisions) > 1000 {
		return manifest, errors.New("at most 1000 decisions per manifest")
	}
	return manifest, nil
}

func validUUID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && id.String() == value
}

func validateDecision(d Decision) error {
	if !validUUID(d.ERPLinkUUID) || !validUUID(d.AppUserUUID) || !validUUID(d.ConfirmedByAppUserUUID) ||
		d.PersonKey == "" || len(d.PersonKey) > 200 || d.Version < 1 ||
		(d.Status != "CONFIRMED" && d.Status != "REVOKED") || d.ConfirmedAt.IsZero() ||
		d.ConfirmedAt.After(time.Now().Add(time.Minute)) || d.Reason == "" || len(d.Reason) > 1000 {
		return errors.New("invalid identity decision, version or confirmation evidence")
	}
	return nil
}

// Apply accepts only explicit decisions from the identity owner. Receipt and
// projection update commit together. Duplicate deliveries are idempotent.
func Apply(ctx context.Context, db *sql.DB, scope Scope, manifest Manifest) (int, error) {
	if manifest.Scope != scope || len(manifest.Decisions) > 1000 {
		return 0, errors.New("manifest scope or size does not match this instance")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = validateScope(ctx, tx, scope); err != nil {
		return 0, err
	}
	seen := make(map[string]bool)
	applied := 0
	for _, decision := range manifest.Decisions {
		if err = validateDecision(decision); err != nil {
			return 0, err
		}
		if seen[decision.ERPLinkUUID] {
			return 0, errors.New("duplicate decision in manifest")
		}
		seen[decision.ERPLinkUUID] = true
		var personID int64
		var active bool
		if err = tx.QueryRowContext(ctx, "SELECT id, is_active FROM people WHERE person_key=?", decision.PersonKey).Scan(&personID, &active); err != nil {
			return 0, errors.New("decision references an unknown local person")
		}
		if decision.Status == "CONFIRMED" && !active {
			return 0, errors.New("cannot confirm an inactive local person")
		}
		var previous Decision
		var previousPersonID int64
		var confirmedAt string
		err = tx.QueryRowContext(ctx, `SELECT person_id, app_user_uuid, erp_link_version, status,
			confirmed_by_app_user_uuid, confirmed_at, reason FROM person_identity_links WHERE erp_link_uuid=?`, decision.ERPLinkUUID).
			Scan(&previousPersonID, &previous.AppUserUUID, &previous.Version, &previous.Status,
				&previous.ConfirmedByAppUserUUID, &confirmedAt, &previous.Reason)
		var previousJSON any
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return 0, err
		default:
			if previousPersonID != personID {
				return 0, errors.New("an ERP link cannot be reassigned to another local person")
			}
			previous.ERPLinkUUID, previous.PersonKey = decision.ERPLinkUUID, decision.PersonKey
			previous.ConfirmedAt, err = time.Parse(time.RFC3339Nano, confirmedAt)
			if err != nil {
				return 0, err
			}
			if decision.Version < previous.Version {
				continue
			}
			if decision.Version == previous.Version {
				if previous.AppUserUUID != decision.AppUserUUID || previous.Status != decision.Status ||
					previous.ConfirmedByAppUserUUID != decision.ConfirmedByAppUserUUID ||
					!previous.ConfirmedAt.Equal(decision.ConfirmedAt) || previous.Reason != decision.Reason {
					return 0, errors.New("same identity version has different content")
				}
				continue
			}
			encoded, encodeErr := json.Marshal(previous)
			if encodeErr != nil {
				return 0, encodeErr
			}
			previousJSON = string(encoded)
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		_, err = tx.ExecContext(ctx, `INSERT INTO person_identity_links
			(person_id, app_user_uuid, erp_link_uuid, erp_link_version, status,
			 confirmed_by_app_user_uuid, confirmed_at, reason, synchronized_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(erp_link_uuid) DO UPDATE SET
				app_user_uuid=excluded.app_user_uuid, erp_link_version=excluded.erp_link_version,
				status=excluded.status, confirmed_by_app_user_uuid=excluded.confirmed_by_app_user_uuid,
				confirmed_at=excluded.confirmed_at, reason=excluded.reason, synchronized_at=excluded.synchronized_at`,
			personID, decision.AppUserUUID, decision.ERPLinkUUID, decision.Version, decision.Status,
			decision.ConfirmedByAppUserUUID, decision.ConfirmedAt.UTC().Format(time.RFC3339Nano), decision.Reason, now)
		if err != nil {
			return 0, fmt.Errorf("identity link conflicts with another local person or application user: %w", err)
		}
		encoded, err := json.Marshal(decision)
		if err != nil {
			return 0, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO identity_link_receipts
			(erp_link_uuid, erp_link_version, previous_decision, applied_decision, applied_at)
			VALUES (?, ?, ?, ?, ?)`, decision.ERPLinkUUID, decision.Version, previousJSON, string(encoded), now)
		if err != nil {
			return 0, err
		}
		applied++
	}
	return applied, tx.Commit()
}

func Lookup(ctx context.Context, db rowQueryer, appUserUUID string) (Link, error) {
	var link Link
	err := db.QueryRowContext(ctx, `SELECT p.id, p.person_key, l.app_user_uuid, l.erp_link_uuid, l.erp_link_version
		FROM person_identity_links l JOIN people p ON p.id=l.person_id
		WHERE l.app_user_uuid=? AND l.status='CONFIRMED' AND p.is_active=1`, appUserUUID).
		Scan(&link.PersonID, &link.PersonKey, &link.AppUserUUID, &link.ERPLinkUUID, &link.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return link, ErrUnlinked
	}
	return link, err
}
