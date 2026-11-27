package mcp

// Tool argument helpers. Arguments arrive as decoded JSON (map[string]any): strings,
// float64 numbers, booleans and null. A key that is present with null means "clear".

import (
	"fmt"
	"strconv"
	"strings"
)

// args are the decoded tool-call arguments.
type args map[string]any

func (a args) str(k string) (string, bool) {
	v, ok := a[k]
	if !ok || v == nil {
		return "", false
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	}
	return fmt.Sprint(v), true
}

func (a args) req(k string) (string, error) {
	s, ok := a.str(k)
	if !ok || s == "" {
		return "", fmt.Errorf("%s is required", k)
	}
	return s, nil
}

// present reports whether k was sent at all (null counts as present, meaning "clear").
func (a args) present(k string) bool { _, ok := a[k]; return ok }

func (a args) isNull(k string) bool {
	v, ok := a[k]
	if !ok {
		return false
	}
	if v == nil {
		return true
	}
	s, isStr := v.(string)
	return isStr && (s == "" || strings.EqualFold(s, "none") || strings.EqualFold(s, "null"))
}

func (a args) bool(k string) bool {
	v, _ := a[k].(bool)
	return v
}

func (a args) int(k string, def int) int {
	if v, ok := a[k].(float64); ok {
		return int(v)
	}
	return def
}
