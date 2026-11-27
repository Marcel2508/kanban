package app

// Generic key/value app settings (table app_settings, migration 9).
// Used by theming; meant to be reused for other admin-configurable settings.

import (
	"database/sql"
	"errors"
	"kanban/internal/store"
	"strconv"
)

// settingGet returns the stored value or "" when unset.
func (a *App) settingGet(key string) string {
	var v string
	err := a.db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&v)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	return v
}

// settingGetDefault returns the stored value, or def when unset.
func (a *App) settingGetDefault(key, def string) string {
	if v := a.settingGet(key); v != "" {
		return v
	}
	return def
}

// settingGetBool parses a stored boolean ("true"/"false"); def when unset or invalid.
func (a *App) settingGetBool(key string, def bool) bool {
	if b, err := strconv.ParseBool(a.settingGet(key)); err == nil {
		return b
	}
	return def
}

// settingSet stores a value; an empty value deletes the key (= back to default).
func settingSet(q store.Querier, key, val string) error {
	if val == "" {
		_, err := q.Exec(`DELETE FROM app_settings WHERE key = ?`, key)
		return err
	}
	_, err := q.Exec(`INSERT INTO app_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, val)
	return err
}

// settingsWithPrefix returns all stored settings whose key starts with prefix.
func (a *App) settingsWithPrefix(prefix string) (map[string]string, error) {
	rows, err := a.db.Query(`SELECT key, value FROM app_settings WHERE key LIKE ? ESCAPE '\'`, likePrefix(prefix))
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

func likePrefix(s string) string {
	esc := make([]rune, 0, len(s)+1)
	for _, r := range s {
		if r == '\\' || r == '%' || r == '_' {
			esc = append(esc, '\\')
		}
		esc = append(esc, r)
	}
	return string(esc) + "%"
}
