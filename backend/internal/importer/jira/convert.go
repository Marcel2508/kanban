package jira

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Small conversion helpers: priorities, link types, keys, timestamps and sprint values.

// mapPriority maps a Jira priority by name (English and German defaults, old and new scheme);
// unknown names fall back to the default priority ids 1 (highest) … 5 (lowest).
func mapPriority(id, name string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "highest", "blocker", "critical", "urgent", "showstopper", "höchste", "kritisch", "dringend", "sehr hoch":
		return "highest", true
	case "high", "major", "hoch", "schwer":
		return "high", true
	case "medium", "normal", "", "mittel":
		return "medium", true
	case "low", "minor", "niedrig", "gering", "geringfügig":
		return "low", true
	case "lowest", "trivial", "niedrigste", "unwesentlich", "unerheblich", "sehr niedrig":
		return "lowest", true
	}
	switch strings.TrimSpace(id) {
	case "1":
		return "highest", true
	case "2":
		return "high", true
	case "3":
		return "medium", true
	case "4":
		return "low", true
	case "5":
		return "lowest", true
	}
	return "medium", false
}

// unmaskEmail turns Jira Server's masked e-mail visibility ("anna at example dot com") back
// into an address; anything that is not a plausible address yields "".
func unmaskEmail(s string) string {
	s = strings.TrimSpace(s)
	if strings.Contains(s, " at ") {
		s = strings.ReplaceAll(strings.ReplaceAll(s, " dot ", "."), " at ", "@")
	}
	if strings.Count(s, "@") != 1 || strings.ContainsAny(s, " \t<>") || strings.HasPrefix(s, "@") || !strings.Contains(s[strings.Index(s, "@"):], ".") {
		return ""
	}
	return s
}

func mapLinkType(name, outward string) string {
	n := strings.ToLower(name + " " + outward)
	switch {
	case strings.Contains(n, "block"):
		return "blocks"
	case strings.Contains(n, "duplicat"):
		return "duplicates"
	}
	return "relates"
}

func keyNumber(key string) int64 {
	i := strings.LastIndex(key, "-")
	if i < 0 {
		return 0
	}
	n, err := strconv.ParseInt(key[i+1:], 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

var timeLayouts = []string{
	"2006-01-02T15:04:05.000-0700",
	"2006-01-02T15:04:05-0700",
	time.RFC3339Nano,
	time.RFC3339,
}

// normalizeTime converts Jira timestamps ("2024-01-15T09:30:00.000+0100") to RFC3339 UTC.
func normalizeTime(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "<null>" {
		return ""
	}
	for _, l := range timeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return ""
}

// normalizeDate returns YYYY-MM-DD for dates and timestamps ("" when unknown).
func normalizeDate(s string) string {
	s = strings.TrimSpace(s)
	if dateRe.MatchString(s) {
		return s
	}
	if t := normalizeTime(s); t != "" {
		return t[:10]
	}
	if len(s) >= 10 && dateRe.MatchString(s[:10]) {
		return s[:10]
	}
	return ""
}

func sprintState(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "active":
		return "active"
	case "closed":
		return "closed"
	}
	return "planned" // future
}

// parseSprints reads the sprint custom field: an array of objects (Cloud, newer DC)
// or of legacy strings "com.atlassian.greenhopper.service.sprint.Sprint@1a2b[id=1,rapidViewId=2,state=CLOSED,name=Sprint 1,…]".
func parseSprints(raw json.RawMessage) []sprintVal {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	var out []sprintVal
	for _, it := range items {
		var obj struct {
			ID           json.Number `json:"id"`
			Name         string      `json:"name"`
			State        string      `json:"state"`
			Goal         string      `json:"goal"`
			StartDate    string      `json:"startDate"`
			EndDate      string      `json:"endDate"`
			CompleteDate string      `json:"completeDate"`
		}
		if err := json.Unmarshal(it, &obj); err == nil && obj.ID != "" {
			out = append(out, sprintVal{ID: obj.ID.String(), Name: obj.Name, State: sprintState(obj.State), Goal: obj.Goal,
				StartDate: obj.StartDate, EndDate: obj.EndDate, CompleteDate: obj.CompleteDate})
			continue
		}
		var str string
		if json.Unmarshal(it, &str) == nil {
			if v, ok := parseLegacySprint(str); ok {
				out = append(out, v)
			}
		}
	}
	return out
}

var legacySprintKeyRe = regexp.MustCompile(`,(id|rapidViewId|state|name|goal|startDate|endDate|completeDate|activatedDate|sequence|autoStartStop|synced|incompleteIssuesDestinationId)=`)

func parseLegacySprint(s string) (sprintVal, bool) {
	open, end := strings.Index(s, "["), strings.LastIndex(s, "]")
	if open < 0 || end <= open {
		return sprintVal{}, false
	}
	body := "," + s[open+1:end]
	idx := legacySprintKeyRe.FindAllStringSubmatchIndex(body, -1)
	kv := map[string]string{}
	for i, m := range idx {
		stop := len(body)
		if i+1 < len(idx) {
			stop = idx[i+1][0]
		}
		v := body[m[1]:stop]
		if v == "<null>" {
			v = ""
		}
		kv[body[m[2]:m[3]]] = v
	}
	if kv["id"] == "" {
		return sprintVal{}, false
	}
	return sprintVal{ID: kv["id"], Name: kv["name"], State: sprintState(kv["state"]), Goal: kv["goal"],
		StartDate: kv["startDate"], EndDate: kv["endDate"], CompleteDate: kv["completeDate"]}, true
}

// pickSprint chooses the sprint an issue belongs to now: active, then future, else the last one.
func pickSprint(vals []sprintVal) sprintVal {
	for _, st := range []string{"active", "planned"} {
		for i := len(vals) - 1; i >= 0; i-- {
			if vals[i].State == st {
				return vals[i]
			}
		}
	}
	return vals[len(vals)-1]
}
