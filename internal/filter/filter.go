// Package filter implements the documented TsugiBoard filter grammar.
//
// The grammar is shared by the UI filter box, global search, and the MCP
// list_tasks/next_task filters. See spec §5.6 and §12.6.
package filter

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"tsugi-board/internal/store"
)

// Expr is a parsed filter: all terms must match (whitespace is AND).
type Expr struct {
	Terms []Term
}

// Term is one whitespace-delimited filter term. Qualifier is "" for plain
// text. Values keep any range/operator prefix for the matcher to interpret.
type Term struct {
	Negated   bool
	Qualifier string
	Value     string
}

var qualifiers = map[string]bool{
	"tag":         true,
	"status":      true,
	"project":     true,
	"title":       true,
	"description": true,
	"url":         true,
	"comment":     true,
	"id":          true,
	"comments":    true,
	"images":      true,
	"created":     true,
	"updated":     true,
	"due":         true,
	"priority":    true,
	"is":          true,
	"has":         true,
	"no":          true,
}

// Parse tokenises a filter query. Double quotes group phrases and make
// qualifier-looking text literal (e.g. `"tag:bug"`). Unknown qualifiers are
// kept as plain-text terms.
func Parse(q string) (Expr, error) {
	tokens, err := tokenize(q)
	if err != nil {
		return Expr{}, err
	}
	terms := make([]Term, 0, len(tokens))
	for _, raw := range tokens {
		terms = append(terms, parseTerm(raw))
	}
	return Expr{Terms: terms}, nil
}

func tokenize(q string) ([]string, error) {
	runes := []rune(q)
	tokens := make([]string, 0)
	var b strings.Builder
	inQuote := false
	has := false

	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if inQuote && r == '\\' && i+1 < len(runes) {
			b.WriteRune(r)
			b.WriteRune(runes[i+1])
			i++
			has = true
			continue
		}
		if r == '"' {
			inQuote = !inQuote
			b.WriteRune(r)
			has = true
			continue
		}
		if !inQuote && unicode.IsSpace(r) {
			if has {
				tokens = append(tokens, b.String())
				b.Reset()
				has = false
			}
			continue
		}
		b.WriteRune(r)
		has = true
	}
	if inQuote {
		return nil, fmt.Errorf("filter: unterminated quote")
	}
	if has {
		tokens = append(tokens, b.String())
	}
	return tokens, nil
}

func parseTerm(raw string) Term {
	negated := false
	if len(raw) > 1 && raw[0] == '-' {
		negated = true
		raw = raw[1:]
	}
	if colon := unquotedColon(raw); colon > 0 {
		qualifier := raw[:colon]
		if qualifiers[qualifier] {
			return Term{
				Negated:   negated,
				Qualifier: qualifier,
				Value:     unquote(raw[colon+1:]),
			}
		}
	}
	return Term{
		Negated:   negated,
		Qualifier: "",
		Value:     unquote(raw),
	}
}

// unquotedColon returns the byte index of the first colon outside double
// quotes, or -1.
func unquotedColon(s string) int {
	inQuote := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if inQuote && i+1 < len(s) {
				i++
			}
		case '"':
			inQuote = !inQuote
		case ':':
			if !inQuote {
				return i
			}
		}
	}
	return -1
}

// unquote strips double-quote delimiters and resolves backslash escapes
// inside quoted sections.
func unquote(s string) string {
	var b strings.Builder
	inQuote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQuote && c == '\\' && i+1 < len(s) {
			i++
			b.WriteByte(s[i])
			continue
		}
		if c == '"' {
			inQuote = !inQuote
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// Match reports whether a task matches every term in e.
//
// is:waiting needs to know which blockers are still unresolved. Callers may
// pass that set as the optional unresolved argument (blocker task ID -> true
// when unresolved). If it is omitted, any non-empty WaitsOn is treated as
// waiting conservatively. Pass a non-nil empty map to mean all blockers are
// resolved.
func Match(e Expr, t store.TaskView, comments []store.Comment, imageCount int, settings store.Settings, unresolved ...map[int64]bool) bool {
	for _, term := range e.Terms {
		// A filter referencing a hidden property (or the disabled priority
		// feature) matches nothing, even when negated. See spec §12.5.
		if termHidden(term, settings) {
			return false
		}
		ok := matchPositive(term, t, comments, imageCount, settings, unresolved)
		if term.Negated {
			ok = !ok
		}
		if !ok {
			return false
		}
	}
	return true
}

func termHidden(term Term, settings store.Settings) bool {
	hidden := func(name string) bool {
		for _, h := range settings.HiddenProperties {
			if strings.EqualFold(h, name) {
				return true
			}
		}
		return false
	}

	switch term.Qualifier {
	case "tag":
		return hidden("tags")
	case "description":
		return hidden("description")
	case "url":
		return hidden("url")
	case "comment", "comments":
		return hidden("comments")
	case "images":
		return hidden("images")
	case "priority":
		return !settings.PriorityEnabled
	case "has", "no":
		switch strings.ToLower(strings.TrimSpace(term.Value)) {
		case "description":
			return hidden("description")
		case "tags":
			return hidden("tags")
		case "url":
			return hidden("url")
		case "comments":
			return hidden("comments")
		case "images":
			return hidden("images")
		case "priority":
			return !settings.PriorityEnabled
		}
	}
	return false
}

func matchPositive(term Term, t store.TaskView, comments []store.Comment, imageCount int, settings store.Settings, unresolved []map[int64]bool) bool {
	switch term.Qualifier {
	case "":
		return plainTextMatch(term.Value, t, comments, settings)
	case "tag":
		for _, tag := range t.Tags {
			if strings.EqualFold(tag, term.Value) {
				return true
			}
		}
		return false
	case "status":
		v := strings.TrimSpace(term.Value)
		if strings.EqualFold(v, "all") {
			return true
		}
		return strings.EqualFold(string(t.Status), v)
	case "project":
		return strings.EqualFold(projectSlug(t), strings.TrimSpace(term.Value))
	case "title":
		return containsFold(t.Title, term.Value)
	case "description":
		return containsFold(t.Description, term.Value)
	case "url":
		return containsFold(t.URL, term.Value)
	case "comment":
		for _, c := range comments {
			if containsFold(c.Body, term.Value) {
				return true
			}
		}
		return false
	case "id":
		return idMatch(term.Value, t)
	case "comments":
		return numericMatch(term.Value, commentCount(t, comments))
	case "images":
		return numericMatch(term.Value, imageCountValue(t, imageCount))
	case "created":
		return dateMatch(term.Value, t.CreatedAt)
	case "updated":
		return dateMatch(term.Value, t.UpdatedAt)
	case "due":
		return dueMatch(term.Value, t.DueDate)
	case "priority":
		return priorityMatch(term.Value, priorityRank(t))
	case "is":
		return isMatch(term.Value, t, unresolved)
	case "has":
		return hasMatch(term.Value, true, t, comments, imageCountValue(t, imageCount))
	case "no":
		return hasMatch(term.Value, false, t, comments, imageCountValue(t, imageCount))
	default:
		return false
	}
}

// plainTextMatch is a case-insensitive substring search over title,
// description, tags, and comment bodies, skipping hidden properties.
func plainTextMatch(needle string, t store.TaskView, comments []store.Comment, settings store.Settings) bool {
	if containsFold(t.Title, needle) {
		return true
	}
	if !isHidden(settings, "description") && containsFold(t.Description, needle) {
		return true
	}
	if !isHidden(settings, "tags") {
		for _, tag := range t.Tags {
			if containsFold(tag, needle) {
				return true
			}
		}
	}
	if !isHidden(settings, "comments") {
		for _, c := range comments {
			if containsFold(c.Body, needle) {
				return true
			}
		}
	}
	return false
}

func isHidden(settings store.Settings, name string) bool {
	for _, h := range settings.HiddenProperties {
		if strings.EqualFold(h, name) {
			return true
		}
	}
	return false
}

func containsFold(haystack, needle string) bool {
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}

func projectSlug(t store.TaskView) string {
	if t.ProjectSlug != "" {
		return t.ProjectSlug
	}
	return t.Task.ProjectSlug
}

// idMatch accepts a global task ID, a per-project task number, or the public
// form <project-slug>#<number>. An optional project: term in the same filter
// scopes numeric matches by project. Numeric values match either the global ID
// or the per-project number because both share the same syntax.
func idMatch(value string, t store.TaskView) bool {
	v := strings.TrimSpace(value)
	if strings.Contains(v, "#") {
		parts := strings.SplitN(v, "#", 2)
		slug := strings.TrimSpace(parts[0])
		num, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || slug == "" {
			return false
		}
		return strings.EqualFold(slug, projectSlug(t)) && t.Number == num
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return false
	}
	return t.ID == int64(n) || t.Number == n
}

func commentCount(t store.TaskView, comments []store.Comment) int {
	if len(comments) > 0 {
		return len(comments)
	}
	return t.CommentCount
}

func imageCountValue(t store.TaskView, imageCount int) int {
	if imageCount != 0 {
		return imageCount
	}
	return t.ImageCount
}

func isMatch(value string, t store.TaskView, unresolved []map[int64]bool) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "human":
		return t.Human
	case "escalated":
		return t.Escalated
	case "waiting":
		return isWaiting(t, unresolved)
	case "archived":
		return !t.ArchivedAt.IsZero()
	case "claimed":
		return t.ClaimKey != ""
	case "blocked":
		return t.Blocked
	default:
		return false
	}
}

func isWaiting(t store.TaskView, unresolved []map[int64]bool) bool {
	if len(t.WaitsOn) == 0 {
		return false
	}
	if len(unresolved) > 0 && unresolved[0] != nil {
		for _, id := range t.WaitsOn {
			if unresolved[0][id] {
				return true
			}
		}
		return false
	}
	return true
}

func hasMatch(prop string, want bool, t store.TaskView, comments []store.Comment, images int) bool {
	var present bool
	switch strings.ToLower(strings.TrimSpace(prop)) {
	case "description":
		present = t.Description != ""
	case "tags":
		present = len(t.Tags) > 0
	case "url":
		present = t.URL != ""
	case "due":
		present = t.DueDate != ""
	case "priority":
		present = t.Priority != nil && strings.TrimSpace(*t.Priority) != ""
	case "comments":
		present = commentCount(t, comments) > 0
	case "images":
		present = images > 0
	default:
		return false
	}
	if want {
		return present
	}
	return !present
}

// splitOperator splits a leading comparison operator. Two-character
// operators are checked before their one-character prefixes.
func splitOperator(s string) (op, rest string, ok bool) {
	for _, prefix := range []string{"<=", ">=", "<", ">"} {
		if strings.HasPrefix(s, prefix) {
			return prefix, s[len(prefix):], true
		}
	}
	return "", s, false
}

func splitRange(s string) (lo, hi string, ok bool) {
	i := strings.Index(s, "..")
	if i < 0 {
		return "", "", false
	}
	return s[:i], s[i+2:], true
}

func compareInt(v int, op string, bound int) bool {
	switch op {
	case "<":
		return v < bound
	case "<=":
		return v <= bound
	case ">":
		return v > bound
	case ">=":
		return v >= bound
	default:
		return false
	}
}

func numericMatch(spec string, n int) bool {
	spec = strings.TrimSpace(spec)
	if op, rest, ok := splitOperator(spec); ok {
		bound, err := strconv.Atoi(strings.TrimSpace(rest))
		if err != nil {
			return false
		}
		return compareInt(n, op, bound)
	}
	if loStr, hiStr, ok := splitRange(spec); ok {
		lo, err1 := strconv.Atoi(strings.TrimSpace(loStr))
		hi, err2 := strconv.Atoi(strings.TrimSpace(hiStr))
		if err1 != nil || err2 != nil {
			return false
		}
		return n >= lo && n <= hi
	}
	want, err := strconv.Atoi(spec)
	if err != nil {
		return false
	}
	return n == want
}

func dateMatch(spec string, ts time.Time) bool {
	spec = strings.TrimSpace(spec)
	day := dateKey(ts.In(time.Local))
	if op, rest, ok := splitOperator(spec); ok {
		bound, ok := parseDay(rest)
		if !ok {
			return false
		}
		return compareInt(day, op, bound)
	}
	if loStr, hiStr, ok := splitRange(spec); ok {
		lo, ok1 := parseDay(loStr)
		hi, ok2 := parseDay(hiStr)
		if !ok1 || !ok2 {
			return false
		}
		return day >= lo && day <= hi
	}
	bound, ok := parseDay(spec)
	if !ok {
		return false
	}
	return day == bound
}

// dueMatch compares a stored YYYY-MM-DD due date. Undated tasks never match a
// due comparison (negation still works at the caller).
func dueMatch(spec, due string) bool {
	due = strings.TrimSpace(due)
	if due == "" {
		return false
	}
	day, ok := parseDay(due)
	if !ok {
		return false
	}
	spec = strings.TrimSpace(spec)
	if op, rest, ok := splitOperator(spec); ok {
		bound, valid := parseDay(rest)
		if !valid {
			return false
		}
		return compareInt(day, op, bound)
	}
	if loStr, hiStr, ok := splitRange(spec); ok {
		lo, ok1 := parseDay(loStr)
		hi, ok2 := parseDay(hiStr)
		if !ok1 || !ok2 {
			return false
		}
		return day >= lo && day <= hi
	}
	bound, valid := parseDay(spec)
	if !valid {
		return false
	}
	return day == bound
}

func dateKey(t time.Time) int {
	return t.Year()*10000 + int(t.Month())*100 + t.Day()
}

func parseDay(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if len(s) != 10 {
		return 0, false
	}
	t, err := time.ParseInLocation("2006-01-02", s, time.Local)
	if err != nil || t.Format("2006-01-02") != s {
		return 0, false
	}
	return dateKey(t), true
}

func priorityMatch(spec string, rank int) bool {
	if rank < 0 {
		return false
	}
	spec = strings.TrimSpace(spec)
	if op, rest, ok := splitOperator(spec); ok {
		bound, ok := parsePriority(rest)
		if !ok {
			return false
		}
		return compareInt(rank, op, bound)
	}
	if loStr, hiStr, ok := splitRange(spec); ok {
		lo, ok1 := parsePriority(loStr)
		hi, ok2 := parsePriority(hiStr)
		if !ok1 || !ok2 {
			return false
		}
		return rank >= lo && rank <= hi
	}
	bound, ok := parsePriority(spec)
	if !ok {
		return false
	}
	return rank == bound
}

func priorityRank(t store.TaskView) int {
	if t.Priority == nil || strings.TrimSpace(*t.Priority) == "" {
		return 2 // unset priority counts as P2 when priority is enabled
	}
	rank, ok := parsePriority(*t.Priority)
	if !ok {
		return -1
	}
	return rank
}

func parsePriority(s string) (int, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) == 2 && s[0] == 'P' && s[1] >= '0' && s[1] <= '3' {
		return int(s[1] - '0'), true
	}
	return 0, false
}
