package integration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
)

type Metadata struct {
	Environment  string `json:"environment"`
	SourceID     string `json:"sourceId"`
	DatasetEpoch string `json:"datasetEpoch"`
	DataRevision string `json:"dataRevision"`
	ExportedAt   string `json:"exportedAt"`
	TimeZone     string `json:"timeZone"`
}

func readMetadata(ctx context.Context, q queryer, scope Scope) (Metadata, error) {
	var m Metadata
	var schema int
	var revision int64
	var issuer string
	err := q.QueryRowContext(ctx, "SELECT schema_version,environment,source_id,issuer,dataset_epoch,data_revision FROM integration_metadata WHERE id=1").Scan(&schema, &m.Environment, &m.SourceID, &issuer, &m.DatasetEpoch, &revision)
	if err != nil {
		return m, err
	}
	if schema != 1 || m.Environment != scope.Environment || m.SourceID != scope.SourceID || issuer != scope.Issuer || revision < 1 {
		return m, errors.New("integration metadata mismatch")
	}
	if _, err = uuid.Parse(m.DatasetEpoch); err != nil {
		return m, errors.New("invalid dataset epoch")
	}
	m.DataRevision = strconv.FormatInt(revision, 10)
	m.ExportedAt = time.Now().UTC().Format(time.RFC3339)
	m.TimeZone = "Europe/Rome"
	return m, nil
}

type LinkFields struct {
	AppUserUUID              *string `json:"appUserUuid"`
	IntegrationIdentityState string  `json:"integrationIdentityState"`
	IntegrationLinkVersion   *string `json:"integrationLinkVersion"`
}
type Person struct {
	PersonKey   string `json:"personKey"`
	DisplayName string `json:"displayName"`
	IsActive    bool   `json:"isActive"`
	LinkFields
}
type Punch struct {
	ID            string  `json:"id"`
	PersonKey     *string `json:"personKey"`
	IdentityState string  `json:"identityState"`
	LinkFields
	OccurredAt      string  `json:"occurredAt"`
	LocalDate       string  `json:"localDate"`
	Action          string  `json:"action"`
	OriginalAction  string  `json:"originalAction"`
	Source          string  `json:"source"`
	AnvizEmployeeID string  `json:"anvizEmployeeId"`
	DeviceID        *string `json:"deviceId"`
}
type Closure struct {
	ID          string `json:"id"`
	Date        string `json:"date"`
	Description string `json:"description"`
}

func validSource(s string) bool { return s == "device" || s == "web" || s == "manual_web" }
func semanticAction(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "in":
		return "entrata"
	case "out":
		return "uscita"
	case "i_pausa":
		return "inizio_pausa"
	case "f_pausa":
		return "fine_pausa"
	case "u_trasf":
		return "inizio_trasferta"
	case "r_trasf":
		return "ritorno_trasferta"
	}
	return "unknown"
}

// Scalar lookups deliberately avoid multiplying rows when imported identity
// data contains duplicate links. Conflict is explicit and no arbitrary UUID leaks.
func linkColumns(linked bool, person string) string {
	if !linked {
		return "0,NULL,NULL,0"
	}
	where := "person_id=" + person + " AND status='CONFIRMED'"
	return "(SELECT COUNT(*) FROM person_identity_links WHERE " + where + ")," +
		"(SELECT app_user_uuid FROM person_identity_links WHERE " + where + " ORDER BY id LIMIT 1)," +
		"(SELECT erp_link_version FROM person_identity_links WHERE " + where + " ORDER BY id LIMIT 1)," +
		"(SELECT COUNT(*) FROM person_identity_links WHERE status='CONFIRMED' AND app_user_uuid=(SELECT app_user_uuid FROM person_identity_links WHERE " + where + " ORDER BY id LIMIT 1))"
}
func linkFields(count, owners int, account sql.NullString, version sql.NullInt64) LinkFields {
	l := LinkFields{IntegrationIdentityState: "unlinked"}
	if count == 0 {
		return l
	}
	u, err := uuid.Parse(account.String)
	if count != 1 || owners != 1 || !account.Valid || err != nil || u == uuid.Nil || !version.Valid || version.Int64 < 1 {
		l.IntegrationIdentityState = "conflict"
		return l
	}
	id := u.String()
	v := strconv.FormatInt(version.Int64, 10)
	l.AppUserUUID = &id
	l.IntegrationLinkVersion = &v
	l.IntegrationIdentityState = "linked"
	return l
}

type selection struct {
	From, To              string
	PersonKeys, DeviceIDs []string
	Source                string
	Active                *bool
	FromDate, ToDate      string
	PageSize              int
}
type position struct {
	ID   int64  `json:"id"`
	Time int64  `json:"time"`
	Key  string `json:"key"`
}

func placeholders(n int) string { return strings.TrimRight(strings.Repeat("?,", n), ",") }

func readPeople(ctx context.Context, tx *sql.Tx, linked bool, s selection, last position, detail string) ([]Person, []position, error) {
	q := "SELECT p.person_key,p.display_name,p.is_active," + linkColumns(linked, "p.id") + " FROM people p WHERE 1=1"
	args := []any{}
	if detail != "" {
		q += " AND p.person_key=?"
		args = append(args, detail)
	}
	if s.Active != nil {
		q += " AND p.is_active=?"
		args = append(args, *s.Active)
	}
	if last.Key != "" {
		q += " AND p.person_key>?"
		args = append(args, last.Key)
	}
	q += " ORDER BY p.person_key LIMIT ?"
	args = append(args, s.PageSize+1)
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	items := []Person{}
	positions := []position{}
	for rows.Next() {
		var p Person
		var n, owners int
		var id sql.NullString
		var version sql.NullInt64
		if err = rows.Scan(&p.PersonKey, &p.DisplayName, &p.IsActive, &n, &id, &version, &owners); err != nil {
			return nil, nil, err
		}
		p.LinkFields = linkFields(n, owners, id, version)
		items = append(items, p)
		positions = append(positions, position{Key: p.PersonKey})
	}
	return items, positions, rows.Err()
}

func readPunches(ctx context.Context, tx *sql.Tx, linked bool, s selection, last position, detail int64) ([]Punch, []position, error) {
	const epoch = "CAST(strftime('%s',r.timestamp) AS INTEGER)"
	interval := "h.anviz_employee_id=r.employee_id AND h.voided_at_utc IS NULL AND h.valid_from_utc<=" + epoch + " AND (h.valid_to_utc IS NULL OR h.valid_to_utc>" + epoch + ")"
	base := "SELECT r.id,r.employee_id,r.timestamp,r.action,r.source,r.device_id," + epoch + " AS occurred," +
		"(SELECT COUNT(*) FROM person_badge_history h WHERE " + interval + ") AS matches," +
		"(SELECT MAX(h.person_id) FROM person_badge_history h WHERE " + interval + ") AS owner," +
		"EXISTS(SELECT 1 FROM person_badge_history h WHERE h.anviz_employee_id=r.employee_id AND h.voided_at_utc IS NULL) AS managed FROM records r WHERE 1=1"
	args := []any{}
	if detail > 0 {
		base += " AND r.id=?"
		args = append(args, detail)
	} else {
		from, _ := time.Parse(time.RFC3339, s.From)
		to, _ := time.Parse(time.RFC3339, s.To)
		base += " AND " + epoch + ">=? AND " + epoch + "<?"
		args = append(args, from.Unix(), to.Unix())
	}
	if s.Source != "" {
		base += " AND r.source=?"
		args = append(args, s.Source)
	}
	if len(s.DeviceIDs) > 0 {
		parts := []string{}
		ids := []any{}
		for _, id := range s.DeviceIDs {
			if id == "unknown" {
				parts = append(parts, "r.device_id IS NULL")
			} else {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			parts = append(parts, "r.device_id IN ("+placeholders(len(ids))+")")
			args = append(args, ids...)
		}
		base += " AND r.source='device' AND (" + strings.Join(parts, " OR ") + ")"
	}
	if last.ID > 0 {
		base += " AND (" + epoch + ">? OR (" + epoch + "=? AND r.id>?))"
		args = append(args, last.Time, last.Time, last.ID)
	}
	q := "WITH m AS (" + base + ") SELECT m.id,m.employee_id,m.timestamp,m.action,m.source,m.device_id,m.occurred,m.matches,m.managed,p.person_key," + linkColumns(linked, "p.id") + " FROM m LEFT JOIN people p ON p.id=m.owner AND m.matches=1 WHERE 1=1"
	if len(s.PersonKeys) > 0 {
		q += " AND p.person_key IN (" + placeholders(len(s.PersonKeys)) + ")"
		for _, key := range s.PersonKeys {
			args = append(args, key)
		}
	}
	q += " ORDER BY m.occurred,m.id LIMIT ?"
	args = append(args, s.PageSize+1)
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	items := []Punch{}
	positions := []position{}
	rome, _ := time.LoadLocation("Europe/Rome")
	for rows.Next() {
		var p Punch
		var id, employee, occurred int64
		var device sql.NullInt64
		var key, account sql.NullString
		var stamp string
		var matches, managed, n, owners int
		var version sql.NullInt64
		if err = rows.Scan(&id, &employee, &stamp, &p.OriginalAction, &p.Source, &device, &occurred, &matches, &managed, &key, &n, &account, &version, &owners); err != nil {
			return nil, nil, err
		}
		t, e := time.Parse(time.RFC3339, stamp)
		if e != nil || t.Nanosecond() != 0 || !validSource(p.Source) {
			return nil, nil, errors.New("invalid source record")
		}
		p.ID = strconv.FormatInt(id, 10)
		p.AnvizEmployeeID = strconv.FormatInt(employee, 10)
		p.OccurredAt = t.UTC().Format(time.RFC3339)
		p.LocalDate = t.In(rome).Format("2006-01-02")
		p.Action = semanticAction(p.OriginalAction)
		if device.Valid {
			v := strconv.FormatInt(device.Int64, 10)
			p.DeviceID = &v
		}
		p.LinkFields = LinkFields{IntegrationIdentityState: "unlinked"}
		switch {
		case managed == 0:
			p.IdentityState = "unmanaged"
		case matches == 0:
			p.IdentityState = "missing_interval"
		case matches != 1 || !key.Valid:
			p.IdentityState = "ambiguous"
			p.IntegrationIdentityState = "conflict"
		default:
			p.IdentityState = "resolved"
			p.PersonKey = &key.String
			p.LinkFields = linkFields(n, owners, account, version)
		}
		items = append(items, p)
		positions = append(positions, position{ID: id, Time: occurred})
	}
	return items, positions, rows.Err()
}

func readClosures(ctx context.Context, tx *sql.Tx, s selection, last position) ([]Closure, []position, error) {
	q := "SELECT id,date,COALESCE(description,'') FROM custom_holidays WHERE date>=? AND date<=?"
	args := []any{s.FromDate, s.ToDate}
	if last.ID > 0 {
		q += " AND (date>? OR (date=? AND id>?))"
		args = append(args, last.Key, last.Key, last.ID)
	}
	q += " ORDER BY date,id LIMIT ?"
	args = append(args, s.PageSize+1)
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	items := []Closure{}
	positions := []position{}
	for rows.Next() {
		var c Closure
		var id int64
		if err = rows.Scan(&id, &c.Date, &c.Description); err != nil {
			return nil, nil, err
		}
		if t, e := time.Parse("2006-01-02", c.Date); e != nil || t.Format("2006-01-02") != c.Date {
			return nil, nil, fmt.Errorf("invalid closure date")
		}
		c.ID = strconv.FormatInt(id, 10)
		items = append(items, c)
		positions = append(positions, position{ID: id, Key: c.Date})
	}
	return items, positions, rows.Err()
}
