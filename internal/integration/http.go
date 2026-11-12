package integration

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const Prefix = "/api/integration/v1"

type Config struct {
	Scope       Scope
	CursorKey   []byte
	DeviceIDs   []uint32
	SyncEnabled bool
	Contract    []byte
}
type Handler struct {
	db         *sql.DB
	cfg        Config
	auth       Authenticator
	cipher     cipher.AEAD
	projection bool
}

func NewHandler(ctx context.Context, db *sql.DB, cfg Config, auth Authenticator) (*Handler, error) {
	if auth == nil || db == nil || len(cfg.CursorKey) != 32 || len(cfg.DeviceIDs) > 128 || len(cfg.Contract) == 0 {
		return nil, errors.New("database, authentication, 32-byte cursor key and contract are required")
	}
	if err := validateScopeConfig(cfg.Scope); err != nil {
		return nil, err
	}
	if err := Validate(ctx, db, cfg.Scope); err != nil {
		return nil, err
	}
	linked, err := projectionAvailable(ctx, db, cfg.Scope)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cfg.CursorKey)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Handler{db: db, cfg: cfg, auth: auth, cipher: aead, projection: linked}, nil
}

type cursorState struct {
	Resource    string   `json:"resource"`
	Fingerprint string   `json:"fingerprint"`
	ClientID    string   `json:"clientId"`
	Epoch       string   `json:"epoch"`
	Revision    string   `json:"revision"`
	Expires     int64    `json:"expires"`
	Position    position `json:"position"`
}

func (h *Handler) seal(state cursorState) (string, error) {
	payload, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, h.cipher.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(h.cipher.Seal(nonce, nonce, payload, []byte(h.cfg.Scope.Environment+"/"+h.cfg.Scope.SourceID))), nil
}
func (h *Handler) open(raw string) (cursorState, error) {
	var state cursorState
	if len(raw) > 8192 {
		return state, errors.New("invalid cursor")
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || len(data) < h.cipher.NonceSize()+h.cipher.Overhead() {
		return state, errors.New("invalid cursor")
	}
	n := h.cipher.NonceSize()
	payload, err := h.cipher.Open(nil, data[:n], data[n:], []byte(h.cfg.Scope.Environment+"/"+h.cfg.Scope.SourceID))
	if err != nil {
		return state, errors.New("invalid cursor")
	}
	err = json.Unmarshal(payload, &state)
	return state, err
}

func problem(w http.ResponseWriter, r *http.Request, status int, code, title string) {
	w.Header().Set("Content-Type", "application/problem+json")
	if status == 401 {
		w.Header().Set("WWW-Authenticate", `Bearer realm="marcatempo-integration"`)
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "urn:marcatempo:problem:" + strings.ToLower(code), "title": title, "status": status, "service": "marcatempo", "code": code, "requestId": w.Header().Get("X-Request-Id")})
}
func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
func validKey(s string) bool {
	if s == "" || len(s) > 128 || !utf8.ValidString(s) || strings.TrimSpace(s) != s {
		return false
	}
	for _, c := range s {
		if c < 32 || c == '/' || c == '\\' {
			return false
		}
	}
	return true
}
func scalar(v url.Values, key string) (string, error) {
	items, ok := v[key]
	if !ok {
		return "", nil
	}
	if len(items) != 1 || items[0] == "" {
		return "", errors.New("invalid parameter")
	}
	return items[0], nil
}
func parseSelection(resource string, v url.Values) (selection, error) {
	s := selection{PageSize: 200}
	allowed := map[string]bool{"cursor": true, "pageSize": true}
	switch resource {
	case "people":
		allowed["active"] = true
	case "punches":
		for _, k := range []string{"from", "to", "personKeys", "source", "deviceIds"} {
			allowed[k] = true
		}
	case "closures":
		allowed["fromDate"] = true
		allowed["toDate"] = true
	default:
		allowed = map[string]bool{}
	}
	for k := range v {
		if !allowed[k] {
			return s, errors.New("unknown parameter")
		}
	}
	for k := range v {
		if k != "personKeys" && k != "deviceIds" {
			if _, err := scalar(v, k); err != nil {
				return s, err
			}
		}
	}
	if raw, _ := scalar(v, "pageSize"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 500 {
			return s, errors.New("invalid page size")
		}
		s.PageSize = n
	}
	if raw, _ := scalar(v, "active"); raw != "" {
		if raw != "true" && raw != "false" {
			return s, errors.New("invalid active filter")
		}
		b := raw == "true"
		s.Active = &b
	}
	if resource == "punches" {
		s.From, _ = scalar(v, "from")
		s.To, _ = scalar(v, "to")
		from, e1 := time.Parse(time.RFC3339, s.From)
		to, e2 := time.Parse(time.RFC3339, s.To)
		if e1 != nil || e2 != nil || from.UTC().Format(time.RFC3339) != s.From || to.UTC().Format(time.RFC3339) != s.To || from.Nanosecond() != 0 || to.Nanosecond() != 0 || !to.After(from) || to.Sub(from) > 34*24*time.Hour {
			return s, errors.New("invalid UTC interval")
		}
		s.Source, _ = scalar(v, "source")
		if s.Source != "" && !validSource(s.Source) {
			return s, errors.New("invalid source")
		}
		if len(v["personKeys"]) > 100 || len(v["deviceIds"]) > 100 {
			return s, errors.New("too many filter values")
		}
		for _, key := range v["personKeys"] {
			if !validKey(key) {
				return s, errors.New("invalid person key")
			}
			s.PersonKeys = append(s.PersonKeys, key)
		}
		for _, id := range v["deviceIds"] {
			if id != "unknown" {
				n, e := strconv.ParseUint(id, 10, 32)
				if e != nil || strconv.FormatUint(n, 10) != id {
					return s, errors.New("invalid device ID")
				}
			}
			s.DeviceIDs = append(s.DeviceIDs, id)
		}
		if len(s.DeviceIDs) > 0 && s.Source != "" && s.Source != "device" {
			return s, errors.New("device and source filters conflict")
		}
		sort.Strings(s.PersonKeys)
		sort.Strings(s.DeviceIDs)
	}
	if resource == "closures" {
		s.FromDate, _ = scalar(v, "fromDate")
		s.ToDate, _ = scalar(v, "toDate")
		a, e1 := time.Parse("2006-01-02", s.FromDate)
		b, e2 := time.Parse("2006-01-02", s.ToDate)
		if e1 != nil || e2 != nil || a.Format("2006-01-02") != s.FromDate || b.Format("2006-01-02") != s.ToDate || b.Before(a) || b.Sub(a) >= 366*24*time.Hour {
			return s, errors.New("invalid date interval")
		}
	}
	return s, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Request-Id", uuid.NewString())
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	path := strings.TrimPrefix(r.URL.Path, Prefix)
	resource, scope, detail := "", "", ""
	switch {
	case path == "/people":
		resource = "people"
		scope = "marcatempo.people.read"
	case strings.HasPrefix(path, "/people/"):
		resource = "person"
		scope = "marcatempo.people.read"
		detail = strings.TrimPrefix(path, "/people/")
	case path == "/punches":
		resource = "punches"
		scope = "marcatempo.punches.read"
	case strings.HasPrefix(path, "/punches/"):
		resource = "punch"
		scope = "marcatempo.punches.read"
		detail = strings.TrimPrefix(path, "/punches/")
	case path == "/calendar/closures":
		resource = "closures"
		scope = "marcatempo.calendar.read"
	case path == "/source-status":
		resource = "status"
		scope = "marcatempo.status.read"
	case path == "/openapi.yaml":
		resource = "contract"
		scope = "marcatempo.status.read"
	default:
		problem(w, r, 404, "NOT_FOUND", "Risorsa non trovata")
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, r, 405, "METHOD_NOT_ALLOWED", "Metodo non consentito")
		return
	}
	auth := strings.Fields(r.Header.Get("Authorization"))
	if len(r.Header.Values("Authorization")) != 1 || len(auth) != 2 || !strings.EqualFold(auth[0], "Bearer") {
		problem(w, r, 401, "UNAUTHENTICATED", "Bearer token richiesto")
		return
	}
	principal, err := h.auth.Authenticate(ctx, auth[1])
	if err != nil {
		problem(w, r, 401, "INVALID_TOKEN", "Token non valido")
		return
	}
	if !principal.Scopes[scope] {
		problem(w, r, 403, "INSUFFICIENT_SCOPE", "Permesso insufficiente")
		return
	}
	if len(r.URL.RawQuery) > 32768 {
		problem(w, r, 400, "INVALID_QUERY", "Parametri troppo estesi")
		return
	}
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		problem(w, r, 400, "INVALID_QUERY", "Parametri non validi")
		return
	}
	s, err := parseSelection(resource, values)
	if err != nil {
		problem(w, r, 400, "INVALID_QUERY", "Parametri, filtri o intervallo non validi")
		return
	}
	var detailID int64
	if resource == "person" && !validKey(detail) {
		problem(w, r, 404, "NOT_FOUND", "Persona non trovata")
		return
	}
	if resource == "punch" {
		detailID, err = strconv.ParseInt(detail, 10, 64)
		if err != nil || detailID <= 0 || strconv.FormatInt(detailID, 10) != detail {
			problem(w, r, 404, "NOT_FOUND", "Timbratura non trovata")
			return
		}
	}
	if resource == "contract" {
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(h.cfg.Contract)
		return
	}
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		problem(w, r, 503, "SOURCE_UNAVAILABLE", "Fonte non disponibile")
		return
	}
	defer tx.Rollback()
	m, err := readMetadata(ctx, tx, h.cfg.Scope)
	if err != nil {
		problem(w, r, 503, "SOURCE_UNAVAILABLE", "Metadati della fonte non disponibili")
		return
	}
	linked, err := projectionAvailable(ctx, tx, h.cfg.Scope)
	if err != nil || linked != h.projection {
		problem(w, r, 503, "IDENTITY_SCOPE_UNAVAILABLE", "Proiezione identità da verificare e migrare")
		return
	}
	encoded, _ := json.Marshal(s)
	sum := sha256.Sum256(encoded)
	fingerprint := hex.EncodeToString(sum[:])
	state := cursorState{Resource: resource, Fingerprint: fingerprint, ClientID: principal.ClientID, Epoch: m.DatasetEpoch, Revision: m.DataRevision, Expires: time.Now().Add(10 * time.Minute).Unix()}
	if raw := values.Get("cursor"); raw != "" {
		state, err = h.open(raw)
		if err != nil || state.Resource != resource || state.Fingerprint != fingerprint || state.ClientID != principal.ClientID {
			problem(w, r, 400, "INVALID_CURSOR", "Cursore non valido per questa richiesta")
			return
		}
		if state.Expires <= time.Now().Unix() {
			problem(w, r, 410, "CURSOR_EXPIRED", "Cursore scaduto")
			return
		}
		if state.Epoch != m.DatasetEpoch {
			problem(w, r, 410, "DATASET_REPLACED", "Dataset sostituito: ripetere la lettura")
			return
		}
		if state.Revision != m.DataRevision {
			problem(w, r, 409, "SNAPSHOT_CHANGED", "Dati modificati: ripetere la lettura completa")
			return
		}
	}
	if resource == "status" {
		devices := []map[string]any{}
		for _, id := range h.cfg.DeviceIDs {
			devices = append(devices, map[string]any{"deviceId": strconv.FormatUint(uint64(id), 10), "coverage": "unknown", "lastAttemptAt": nil, "lastSuccessfulSyncAt": nil})
		}
		if tx.Commit() != nil {
			problem(w, r, 503, "SOURCE_UNAVAILABLE", "Fonte non disponibile")
			return
		}
		writeJSON(w, struct {
			Metadata
			APIVersion  string `json:"apiVersion"`
			SyncEnabled bool   `json:"syncEnabled"`
			Projection  bool   `json:"identityProjectionAvailable"`
			Coverage    string `json:"acquisitionCoverage"`
			Devices     any    `json:"devices"`
		}{m, "1.0.0", h.cfg.SyncEnabled, linked, "unknown", devices})
		return
	}
	var items any
	var positions []position
	var count int
	switch resource {
	case "people", "person":
		var rows []Person
		rows, positions, err = readPeople(ctx, tx, linked, s, state.Position, detail)
		count = len(rows)
		if count > s.PageSize {
			rows = rows[:s.PageSize]
		}
		items = rows
		if resource == "person" && count > 0 {
			items = rows[0]
		}
	case "punches", "punch":
		var rows []Punch
		rows, positions, err = readPunches(ctx, tx, linked, s, state.Position, detailID)
		count = len(rows)
		if count > s.PageSize {
			rows = rows[:s.PageSize]
		}
		items = rows
		if resource == "punch" && count > 0 {
			items = rows[0]
		}
	case "closures":
		var rows []Closure
		rows, positions, err = readClosures(ctx, tx, s, state.Position)
		count = len(rows)
		if count > s.PageSize {
			rows = rows[:s.PageSize]
		}
		items = rows
	}
	if err != nil || tx.Commit() != nil {
		problem(w, r, 503, "SOURCE_UNAVAILABLE", "Dati della fonte non disponibili")
		return
	}
	if resource == "person" || resource == "punch" {
		if count == 0 {
			problem(w, r, 404, "NOT_FOUND", "Risorsa non trovata")
			return
		}
		writeJSON(w, struct {
			Metadata
			Item any `json:"item"`
		}{m, items})
		return
	}
	var next *string
	more := count > s.PageSize
	if more {
		state.Position = positions[s.PageSize-1]
		raw, e := h.seal(state)
		if e != nil {
			problem(w, r, 503, "CURSOR_UNAVAILABLE", "Cursore non disponibile")
			return
		}
		next = &raw
	}
	writeJSON(w, struct {
		Metadata
		Items any     `json:"items"`
		Next  *string `json:"nextCursor"`
		More  bool    `json:"hasMore"`
	}{m, items, next, more})
}

// ReadCursorKey accepts one base64-encoded, 32-byte file-backed secret.
func ReadCursorKey(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, 4097))
	if err != nil || len(data) > 4096 {
		return nil, errors.New("invalid cursor key file")
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil || len(key) != 32 {
		return nil, errors.New("cursor key must encode exactly 32 random bytes")
	}
	return key, nil
}
