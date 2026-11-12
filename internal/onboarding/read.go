package onboarding

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

type Person struct {
	ID           int64  `json:"-"`
	PersonKey    string `json:"personKey"`
	DisplayName  string `json:"displayName"`
	Active       bool   `json:"isActive"`
	CurrentBadge *int   `json:"currentBadge"`
}
type Assignment struct {
	ID           int64  `json:"id"`
	PersonID     int64  `json:"-"`
	PersonKey    string `json:"personKey"`
	DisplayName  string `json:"displayName"`
	PersonActive bool   `json:"personActive"`
	EmployeeID   int    `json:"employeeId"`
	CardSerial   int64  `json:"cardSerial"`
	From         int64  `json:"from"`
	To           *int64 `json:"to"`
	Voided       *int64 `json:"voidedAt"`
}
type Candidate struct {
	EmployeeID          int           `json:"employeeId"`
	DisplayName         string        `json:"displayName"`
	IsAdmin             bool          `json:"isAdmin"`
	Observations        []Observation `json:"observations"`
	History             []Assignment  `json:"history"`
	Version             string        `json:"version"`
	ObservationHash     string        `json:"-"`
	Status              string        `json:"status"`
	CardSerial          *int64        `json:"cardSerial"`
	ConflictingProfiles bool          `json:"conflictingProfiles"`
}
type CandidatePage struct {
	Items      []Candidate `json:"items"`
	NextAfter  *int        `json:"nextAfter"`
	ServerTime string      `json:"serverTime"`
}

func digest(value any) string {
	data, _ := json.Marshal(value)
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}
func argsFor(ids []int) []any {
	result := make([]any, len(ids))
	for i, id := range ids {
		result[i] = id
	}
	return result
}
func marks(n int) string { return strings.TrimRight(strings.Repeat("?,", n), ",") }
func readAssignments(ctx context.Context, q queryer, where string, args ...any) ([]Assignment, error) {
	rows, err := q.QueryContext(ctx, `SELECT h.id,h.person_id,p.person_key,p.display_name,p.is_active,h.anviz_employee_id,h.card_serial,h.valid_from_utc,h.valid_to_utc,h.voided_at_utc
	 FROM person_badge_history h JOIN people p ON p.id=h.person_id WHERE `+where+` ORDER BY h.id LIMIT 5001`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Assignment{}
	for rows.Next() {
		var a Assignment
		var end, void sql.NullInt64
		if err = rows.Scan(&a.ID, &a.PersonID, &a.PersonKey, &a.DisplayName, &a.PersonActive, &a.EmployeeID, &a.CardSerial, &a.From, &end, &void); err != nil {
			return nil, err
		}
		if end.Valid {
			v := end.Int64
			a.To = &v
		}
		if void.Valid {
			v := void.Int64
			a.Voided = &v
		}
		items = append(items, a)
	}
	if len(items) > 5000 {
		return nil, invalid("Storico troppo esteso: restringere la ricerca")
	}
	return items, rows.Err()
}
func hydrate(ctx context.Context, q queryer, items []Candidate) ([]Candidate, error) {
	if len(items) == 0 {
		return items, nil
	}
	ids := make([]int, len(items))
	index := map[int]int{}
	for i := range items {
		ids[i] = items[i].EmployeeID
		index[ids[i]] = i
		items[i].Observations = []Observation{}
		items[i].History = []Assignment{}
	}
	args := argsFor(ids)
	rows, err := q.QueryContext(ctx, "SELECT device_id,employee_id,display_name,card_serial,first_seen_at,last_seen_at,version FROM people_profile_observations WHERE employee_id IN ("+marks(len(ids))+") ORDER BY employee_id,device_id LIMIT 12801", args...)
	if err != nil {
		return nil, err
	}
	seen := 0
	for rows.Next() {
		var o Observation
		var card sql.NullInt64
		if err = rows.Scan(&o.DeviceID, &o.EmployeeID, &o.DisplayName, &card, &o.FirstSeenAt, &o.LastSeenAt, &o.Version); err != nil {
			break
		}
		if card.Valid {
			v := card.Int64
			o.CardSerial = &v
		}
		i := index[o.EmployeeID]
		items[i].Observations = append(items[i].Observations, o)
		seen++
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return nil, err
	}
	if seen > 12800 {
		return nil, invalid("Troppi profili per pagina")
	}
	history, err := readAssignments(ctx, q, "h.anviz_employee_id IN ("+marks(len(ids))+")", args...)
	if err != nil {
		return nil, err
	}
	for _, a := range history {
		i := index[a.EmployeeID]
		items[i].History = append(items[i].History, a)
	}
	rows, err = q.QueryContext(ctx, `SELECT employee_id,observation_hash,person_key FROM people_onboarding_operations WHERE id IN
	 (SELECT MAX(id) FROM people_onboarding_operations WHERE employee_id IN (`+marks(len(ids))+`) GROUP BY employee_id)`, args...)
	if err != nil {
		return nil, err
	}
	ack := map[int][2]string{}
	for rows.Next() {
		var id int
		var hash, key string
		if err = rows.Scan(&id, &hash, &key); err != nil {
			break
		}
		ack[id] = [2]string{hash, key}
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	for i := range items {
		c := &items[i]
		obs := []any{}
		cards := map[int64]bool{}
		missing := false
		for _, o := range c.Observations {
			obs = append(obs, struct {
				Device  uint32
				Name    string
				Card    *int64
				Version int64
			}{o.DeviceID, o.DisplayName, o.CardSerial, o.Version})
			if o.CardSerial != nil {
				cards[*o.CardSerial] = true
			} else {
				missing = true
			}
		}
		c.ObservationHash = digest(struct {
			Employee int
			Name     string
			Observed []any
		}{c.EmployeeID, c.DisplayName, obs})
		c.Version = digest(struct {
			Hash    string
			Admin   bool
			History []Assignment
		}{c.ObservationHash, c.IsAdmin, c.History})
		c.ConflictingProfiles = len(cards) > 1 || (len(cards) > 0 && missing)
		if len(cards) == 1 {
			for card := range cards {
				v := card
				c.CardSerial = &v
			}
		}
		active := []Assignment{}
		for _, a := range c.History {
			if a.Voided == nil && a.From <= now && (a.To == nil || *a.To > now) {
				active = append(active, a)
			}
		}
		c.Status = "new_profile"
		if len(c.History) > 0 {
			c.Status = "history_to_review"
		}
		if len(active) == 0 && len(c.Observations) == 0 {
			for _, a := range c.History {
				if a.Voided == nil {
					c.Status = "historical_only"
					break
				}
			}
		}
		if c.ConflictingProfiles {
			c.Status = "conflicting_profiles"
			continue
		}
		if len(active) > 1 {
			c.Status = "ambiguous_history"
			continue
		}
		if len(active) == 1 {
			a := active[0]
			c.Status = "managed"
			if len(c.Observations) > 0 && (c.CardSerial == nil || *c.CardSerial != a.CardSerial || !strings.EqualFold(strings.TrimSpace(c.DisplayName), strings.TrimSpace(a.DisplayName))) {
				if ack[c.EmployeeID] != [2]string{c.ObservationHash, a.PersonKey} || c.CardSerial == nil || *c.CardSerial != a.CardSerial {
					c.Status = "profile_changed"
				}
			}
			if !a.PersonActive {
				c.Status = "inactive_person"
			}
		}
	}
	return items, nil
}
func candidate(ctx context.Context, q queryer, id int) (Candidate, error) {
	var c Candidate
	if err := q.QueryRowContext(ctx, "SELECT id,COALESCE(name,''),is_admin FROM employees WHERE id=?", id).Scan(&c.EmployeeID, &c.DisplayName, &c.IsAdmin); err != nil {
		if err == sql.ErrNoRows {
			return c, invalid("Utente Anviz non trovato: acquisire prima il profilo")
		}
		return c, err
	}
	items, err := hydrate(ctx, q, []Candidate{c})
	if err != nil {
		return c, err
	}
	return items[0], nil
}
func (s *Service) Candidates(ctx context.Context, after int, search string) (CandidatePage, error) {
	page := CandidatePage{Items: []Candidate{}, ServerTime: time.Now().UTC().Format(time.RFC3339)}
	if after < 0 || len(search) > 100 {
		return page, invalid("Ricerca non valida")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	q := "SELECT id,COALESCE(name,''),is_admin FROM employees WHERE id>?"
	args := []any{after}
	if search != "" {
		q += " AND (instr(lower(COALESCE(name,'')),lower(?))>0 OR instr(CAST(id AS TEXT),?)>0)"
		args = append(args, search, search)
	}
	rows, err := tx.QueryContext(ctx, q+" ORDER BY id LIMIT 101", args...)
	if err != nil {
		return page, err
	}
	items := []Candidate{}
	for rows.Next() {
		var c Candidate
		if err = rows.Scan(&c.EmployeeID, &c.DisplayName, &c.IsAdmin); err != nil {
			break
		}
		items = append(items, c)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return page, err
	}
	if len(items) > 100 {
		v := items[99].EmployeeID
		page.NextAfter = &v
		items = items[:100]
	}
	items, err = hydrate(ctx, tx, items)
	if err != nil {
		return page, err
	}
	for _, c := range items {
		if c.Status != "managed" && c.Status != "historical_only" {
			page.Items = append(page.Items, c)
		}
	}
	return page, tx.Commit()
}
func (s *Service) People(ctx context.Context, search string) ([]Person, bool, error) {
	if len(search) > 100 {
		return nil, false, invalid("Ricerca troppo estesa")
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT p.id,p.person_key,p.display_name,p.is_active,
	 (SELECT anviz_employee_id FROM person_badge_history WHERE person_id=p.id AND voided_at_utc IS NULL AND valid_from_utc<=? AND (valid_to_utc IS NULL OR valid_to_utc>?) ORDER BY valid_from_utc DESC,id DESC LIMIT 1)
	 FROM people p WHERE instr(lower(p.display_name),lower(?))>0 ORDER BY p.display_name,p.id LIMIT 51`, time.Now().Unix(), time.Now().Unix(), search)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items := []Person{}
	for rows.Next() {
		var p Person
		var badge sql.NullInt64
		if err = rows.Scan(&p.ID, &p.PersonKey, &p.DisplayName, &p.Active, &badge); err != nil {
			return nil, false, err
		}
		if badge.Valid {
			v := int(badge.Int64)
			p.CurrentBadge = &v
		}
		items = append(items, p)
	}
	more := len(items) > 50
	if more {
		items = items[:50]
	}
	return items, more, rows.Err()
}

type AuditItem struct {
	ID          int64           `json:"id"`
	OperationID string          `json:"operationId"`
	EmployeeID  int             `json:"employeeId"`
	DisplayName string          `json:"displayName"`
	Actor       string          `json:"actor"`
	CreatedAt   int64           `json:"createdAt"`
	Result      json.RawMessage `json:"result"`
}

func (s *Service) Audit(ctx context.Context, employee int, before int64) ([]AuditItem, error) {
	q := "SELECT id,operation_id,employee_id,display_name,actor,created_at,result_json FROM people_onboarding_operations WHERE 1=1"
	args := []any{}
	if employee > 0 {
		q += " AND employee_id=?"
		args = append(args, employee)
	}
	if before > 0 {
		q += " AND id<?"
		args = append(args, before)
	}
	rows, err := s.DB.QueryContext(ctx, q+" ORDER BY id DESC LIMIT 20", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []AuditItem{}
	for rows.Next() {
		var item AuditItem
		var raw string
		if err = rows.Scan(&item.ID, &item.OperationID, &item.EmployeeID, &item.DisplayName, &item.Actor, &item.CreatedAt, &raw); err != nil {
			return nil, err
		}
		item.Result = json.RawMessage(raw)
		items = append(items, item)
	}
	return items, rows.Err()
}

func sortedIDs(set map[int]bool) []int {
	ids := make([]int, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	return ids
}
func cardValue(raw string) (int64, error) {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 || n > 4294967295 || strconv.FormatInt(n, 10) != raw {
		return 0, invalid("Inserire il seriale numerico del badge (1–4294967295)")
	}
	return n, nil
}
