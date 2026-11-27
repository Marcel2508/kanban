package openproject

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
)

// Text helpers: ISO-8601 durations and OpenProject Markdown/HTML cleanup.

var isoDurationRe = regexp.MustCompile(`^P(?:(\d+(?:\.\d+)?)W)?(?:(\d+(?:\.\d+)?)D)?(?:T(?:(\d+(?:\.\d+)?)H)?(?:(\d+(?:\.\d+)?)M)?(?:(\d+(?:\.\d+)?)S)?)?$`)

// parseISODurationHours parses ISO-8601 durations like "PT5H30M" or "P1DT2H" into hours (1 day = 24 h).
func parseISODurationHours(s string) (float64, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	m := isoDurationRe.FindStringSubmatch(s)
	if m == nil || s == "P" || s == "PT" {
		return 0, fmt.Errorf("invalid duration %q", s)
	}
	f := func(v string) float64 {
		if v == "" {
			return 0
		}
		x, _ := strconv.ParseFloat(v, 64)
		return x
	}
	return f(m[1])*7*24 + f(m[2])*24 + f(m[3]) + f(m[4])/60 + f(m[5])/3600, nil
}

var (
	mentionRe      = regexp.MustCompile(`(?is)<mention\b([^>]*)>(.*?)</mention>`)
	attrRe         = regexp.MustCompile(`(?i)\b(data-[a-z-]+|src|alt)\s*=\s*"([^"]*)"`)
	imgRe          = regexp.MustCompile(`(?is)<img\b([^>]*)/?>`)
	brRe           = regexp.MustCompile(`(?i)<br\s*/?>`)
	blockTagRe     = regexp.MustCompile(`(?i)</?(p|div|figure|figcaption)\b[^>]*>`)
	inlineRe       = regexp.MustCompile(`(?i)</?(span|u|ins|font|macro)\b[^>]*>`)
	manyNewlinesRe = regexp.MustCompile(`\n{3,}`)
)

func htmlAttrs(s string) map[string]string {
	out := map[string]string{}
	for _, m := range attrRe.FindAllStringSubmatch(s, -1) {
		out[strings.ToLower(m[1])] = html.UnescapeString(m[2])
	}
	return out
}

// cleanMarkdown converts OpenProject's Markdown (CKEditor output with some HTML) into plain Markdown:
// user mentions → @login (or the visible name), work package mentions → KEY-123, images → Markdown images,
// line breaks and wrapper tags removed. Code blocks are left untouched.
func cleanMarkdown(s string, loginOf func(int64) (string, bool), key string) string {
	if s == "" {
		return ""
	}
	var out strings.Builder
	lines := strings.SplitAfter(s, "\n")
	inFence := false
	var chunk strings.Builder
	flush := func() {
		out.WriteString(cleanChunk(chunk.String(), loginOf, key))
		chunk.Reset()
	}
	for _, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			if !inFence {
				flush()
			}
			inFence = !inFence
			out.WriteString(ln)
			continue
		}
		if inFence {
			out.WriteString(ln)
			continue
		}
		chunk.WriteString(ln)
	}
	flush()
	return strings.TrimSpace(manyNewlinesRe.ReplaceAllString(out.String(), "\n\n"))
}

func cleanChunk(s string, loginOf func(int64) (string, bool), key string) string {
	s = activeContentRe.ReplaceAllString(s, "")
	s = mentionRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := mentionRe.FindStringSubmatch(m)
		attrs := htmlAttrs(sub[1])
		text := strings.TrimSpace(html.UnescapeString(stripTags(sub[2])))
		if t := attrs["data-text"]; t != "" {
			text = t
		}
		switch attrs["data-type"] {
		case "user":
			if id, err := strconv.ParseInt(attrs["data-id"], 10, 64); err == nil && loginOf != nil {
				if login, ok := loginOf(id); ok {
					return "@" + login
				}
			}
			if !strings.HasPrefix(text, "@") {
				text = "@" + text
			}
			return text
		case "work_package":
			if id := attrs["data-id"]; id != "" {
				return key + "-" + id
			}
			return strings.TrimPrefix(text, "#")
		}
		return text
	})
	s = imgRe.ReplaceAllStringFunc(s, func(m string) string {
		attrs := htmlAttrs(m)
		src := attrs["src"]
		if src == "" {
			return ""
		}
		alt := strings.NewReplacer("[", "", "]", "").Replace(attrs["alt"])
		if alt == "" {
			alt = "image"
		}
		if !safeImageSrc(src) {
			return alt // unknown or unsafe scheme: keep only the description
		}
		return fmt.Sprintf("![%s](%s)", alt, src)
	})
	s = brRe.ReplaceAllString(s, "\n")
	s = blockTagRe.ReplaceAllString(s, "\n")
	s = inlineRe.ReplaceAllString(s, "")
	return s
}

var (
	tagRe = regexp.MustCompile(`<[^>]*>`)
	// activeContentRe removes script/style/iframe elements including their content.
	activeContentRe = regexp.MustCompile(`(?is)<script\b.*?</script\s*>|<style\b.*?</style\s*>|<iframe\b.*?</iframe\s*>`)
)

// safeImageSrc accepts absolute http(s) URLs and root-relative paths (attachments on the same
// instance) without characters that would break the Markdown image syntax.
func safeImageSrc(src string) bool {
	if strings.ContainsAny(src, " ()<>\n") {
		return false
	}
	l := strings.ToLower(src)
	return strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://") || (strings.HasPrefix(src, "/") && !strings.HasPrefix(src, "//"))
}

func stripTags(s string) string { return tagRe.ReplaceAllString(s, "") }
