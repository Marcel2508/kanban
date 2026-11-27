package settings

// Generic key/value app settings (table app_settings).

import (
	"database/sql"
	"errors"
	"kanban/internal/store"
	"kanban/internal/textx"
	"strconv"
)

// Get returns the stored value or "" when unset.
func (svc *Service) Get(key string) string {
	var v string
	err := svc.DB.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&v)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	return v
}

// GetDefault returns the stored value, or def when unset.
func (svc *Service) GetDefault(key, def string) string {
	if v := svc.Get(key); v != "" {
		return v
	}
	return def
}

// GetBool parses a stored boolean ("true"/"false"); def when unset or invalid.
func (svc *Service) GetBool(key string, def bool) bool {
	if b, err := strconv.ParseBool(svc.Get(key)); err == nil {
		return b
	}
	return def
}

// Set stores a value; an empty value deletes the key (= back to default).
func Set(q store.Querier, key, val string) error {
	if val == "" {
		_, err := q.Exec(`DELETE FROM app_settings WHERE key = ?`, key)
		return err
	}
	_, err := q.Exec(`INSERT INTO app_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, val)
	return err
}

// WithPrefix returns all stored settings whose key starts with prefix.
func (svc *Service) WithPrefix(prefix string) (map[string]string, error) {
	rows, err := svc.DB.Query(`SELECT key, value FROM app_settings WHERE key LIKE ? ESCAPE '\'`, textx.LikePrefix(prefix))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}
