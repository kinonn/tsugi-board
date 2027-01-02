// Package cli implements TsugiBoard's thin HTTP client subcommands.
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"tsugi-board/internal/service"
	"tsugi-board/internal/store"
)

const defaultServerURL = "http://localhost:4242"

const usageText = `usage: tsugi [serve] [--port N] [--listen ADDR] [--data-dir DIR]
       tsugi --version
       tsugi [--server URL] add "<title>" [-p project] [-d description] [--tags a,b] [--priority P1] [--status todo] [--waits-on ref]... [--human]
       tsugi [--server URL] export [-f md|json] [-p project] [-o file]
       tsugi [--server URL] mcp
`

// Main runs a client subcommand (add, export, mcp) or --version and returns
// the process exit code. Server dispatch stays in cmd/tsugi.
func Main(args []string, stdout, stderr io.Writer, getenv func(string) string, version string) int {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	if version == "" {
		version = "dev"
	}

	globalServer, rest, code := peelLeadingGlobals(args, stdout, stderr, version)
	if code >= 0 {
		return code
	}
	if len(rest) == 0 {
		return usageError(stderr, "")
	}
	sub := rest[0]
	subArgs := rest[1:]
	switch sub {
	case "add":
		return runAdd(subArgs, globalServer, stdout, stderr, getenv)
	case "export":
		return runExport(subArgs, globalServer, stdout, stderr, getenv)
	case "mcp":
		return runMCP(subArgs, globalServer, stdout, stderr, getenv)
	default:
		return usageError(stderr, "unknown subcommand %q", sub)
	}
}

// peelLeadingGlobals consumes leading --version and --server flags. It returns
// code >= 0 when the command is finished (version or usage error).
func peelLeadingGlobals(args []string, stdout, stderr io.Writer, version string) (server string, rest []string, code int) {
	i := 0
	for i < len(args) {
		a := args[i]
		switch {
		case a == "--version":
			fmt.Fprintf(stdout, "tsugi %s\n", version)
			return "", nil, 0
		case a == "--server":
			if i+1 >= len(args) {
				return "", nil, usageError(stderr, "--server requires a URL")
			}
			server = args[i+1]
			i += 2
		case strings.HasPrefix(a, "--server="):
			server = strings.TrimPrefix(a, "--server=")
			i++
		default:
			return server, args[i:], -1
		}
	}
	return server, nil, -1
}

func usageError(stderr io.Writer, format string, args ...any) int {
	if format != "" {
		fmt.Fprintf(stderr, "tsugi: "+format+"\n", args...)
	}
	fmt.Fprint(stderr, usageText)
	return 2
}

func resolveBaseURL(flagURL string, getenv func(string) string) string {
	if v := strings.TrimSpace(flagURL); v != "" {
		return strings.TrimRight(v, "/")
	}
	if v := strings.TrimSpace(getenv("TSUGI_SERVER_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return defaultServerURL
}

// listFlag collects repeatable and/or comma-separated flag values.
type listFlag struct {
	values []string
}

func (l *listFlag) String() string { return strings.Join(l.values, ",") }

func (l *listFlag) Set(raw string) error {
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			l.values = append(l.values, part)
		}
	}
	return nil
}

// parseInterspersed parses flags that may appear before or after positional
// arguments, which the standard flag package does not allow.
func parseInterspersed(fs *flag.FlagSet, args []string, valueFlags, boolFlags map[string]bool) ([]string, error) {
	var (
		ordered     []string
		positionals []string
	)
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if len(a) > 1 && strings.HasPrefix(a, "-") {
			name := a
			if eq := strings.IndexByte(a, '='); eq >= 0 {
				name = a[:eq]
			}
			name = strings.TrimLeft(name, "-")
			if valueFlags[name] && !strings.Contains(a, "=") {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("flag needs an argument: %s", a)
				}
				ordered = append(ordered, a, args[i+1])
				i++
				continue
			}
			ordered = append(ordered, a)
			continue
		}
		positionals = append(positionals, a)
	}
	if err := fs.Parse(ordered); err != nil {
		return nil, err
	}
	if fs.NArg() > 0 {
		positionals = append(positionals, fs.Args()...)
	}
	return positionals, nil
}

type apiClient struct {
	base string
	hc   *http.Client
}

func newAPIClient(base string) *apiClient {
	return &apiClient{base: base, hc: &http.Client{Timeout: 60 * time.Second}}
}

type apiHTTPError struct {
	status int
	msg    string
}

func (e *apiHTTPError) Error() string { return e.msg }

func (c *apiClient) doJSON(method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &apiHTTPError{status: resp.StatusCode, msg: apiErrorText(resp.StatusCode, data)}
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}

func apiErrorText(status int, data []byte) string {
	var payload struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(data, &payload); err == nil && strings.TrimSpace(payload.Error) != "" {
		return payload.Error
	}
	if msg := strings.TrimSpace(string(data)); msg != "" {
		return fmt.Sprintf("server returned HTTP %d: %s", status, msg)
	}
	return fmt.Sprintf("server returned HTTP %d", status)
}

func runAdd(args []string, globalServer string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var (
		project, desc, priority, status string
		server                          = globalServer
		tags, waits                     listFlag
		human                           bool
	)
	fs.StringVar(&project, "p", "", "project slug")
	fs.StringVar(&project, "project", "", "project slug")
	fs.StringVar(&desc, "d", "", "description")
	fs.StringVar(&desc, "description", "", "description")
	fs.Var(&tags, "tags", "comma-separated tags")
	fs.StringVar(&priority, "priority", "", "priority P0..P3")
	fs.StringVar(&status, "status", "", "status column")
	fs.Var(&waits, "waits-on", "task ref to wait on (repeatable/comma-separated)")
	fs.BoolVar(&human, "human", false, "mark as human-owned")
	fs.StringVar(&server, "server", globalServer, "server base URL")

	valueFlags := map[string]bool{
		"p": true, "project": true, "d": true, "description": true,
		"tags": true, "priority": true, "status": true, "waits-on": true,
		"server": true,
	}
	boolFlags := map[string]bool{"human": true}
	pos, err := parseInterspersed(fs, args, valueFlags, boolFlags)
	if err != nil {
		return usageError(stderr, "%v", err)
	}
	if len(pos) != 1 {
		return usageError(stderr, "add requires exactly one title")
	}

	in := service.CreateInput{
		Project:     project,
		Title:       pos[0],
		Description: desc,
		Status:      store.TaskStatus(status),
		Human:       human,
	}
	if len(tags.values) > 0 {
		in.Tags = tags.values
	}
	if priority != "" {
		p := priority
		in.Priority = &p
	}
	if len(waits.values) > 0 {
		in.WaitsOn = waits.values
	}

	c := newAPIClient(resolveBaseURL(server, getenv))
	var created service.TaskOut
	if err := c.doJSON(http.MethodPost, "/api/tasks", in, &created); err != nil {
		fmt.Fprintf(stderr, "tsugi: %v\n", err)
		return 1
	}
	ref := created.Ref
	if ref == "" {
		ref = fmt.Sprintf("%s#%d", created.Project, created.Number)
	}
	fmt.Fprintln(stdout, ref)
	return 0
}

type projectOut struct {
	ID       int64  `json:"id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
	Position int    `json:"position"`
}

type taskDetailResponse struct {
	Task     service.TaskOut      `json:"task"`
	Comments []service.CommentOut `json:"comments"`
}

type exportJSONPayload struct {
	Tasks    []service.TaskOut               `json:"tasks"`
	Comments map[string][]service.CommentOut `json:"comments"`
}

func runExport(args []string, globalServer string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var (
		format, project, output string
		server                  = globalServer
	)
	fs.StringVar(&format, "f", "md", "output format: md or json")
	fs.StringVar(&format, "format", "md", "output format: md or json")
	fs.StringVar(&project, "p", "", "project slug")
	fs.StringVar(&project, "project", "", "project slug")
	fs.StringVar(&output, "o", "", "output file")
	fs.StringVar(&output, "output", "", "output file")
	fs.StringVar(&server, "server", globalServer, "server base URL")

	valueFlags := map[string]bool{
		"f": true, "format": true, "p": true, "project": true,
		"o": true, "output": true, "server": true,
	}
	pos, err := parseInterspersed(fs, args, valueFlags, map[string]bool{})
	if err != nil {
		return usageError(stderr, "%v", err)
	}
	if len(pos) != 0 {
		return usageError(stderr, "export takes no positional arguments")
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format != "md" && format != "json" {
		return usageError(stderr, "invalid export format %q (want md or json)", format)
	}

	c := newAPIClient(resolveBaseURL(server, getenv))
	var projectsResp struct {
		Projects []projectOut `json:"projects"`
	}
	if err := c.doJSON(http.MethodGet, "/api/projects", nil, &projectsResp); err != nil {
		fmt.Fprintf(stderr, "tsugi: %v\n", err)
		return 1
	}
	query := url.Values{}
	query.Set("all", "true")
	if project != "" {
		query.Set("project", project)
	}
	var tasksResp struct {
		Tasks []service.TaskOut `json:"tasks"`
	}
	if err := c.doJSON(http.MethodGet, "/api/tasks?"+query.Encode(), nil, &tasksResp); err != nil {
		// Older servers lack the export read; fall back to the board payload.
		var he *apiHTTPError
		if errors.As(err, &he) && he.status == http.StatusNotFound {
			boardQuery := url.Values{}
			boardQuery.Set("done", "all")
			if project != "" {
				boardQuery.Set("project", project)
			}
			tasksResp.Tasks = nil
			if berr := c.doJSON(http.MethodGet, "/api/board?"+boardQuery.Encode(), nil, &tasksResp); berr != nil {
				fmt.Fprintf(stderr, "tsugi: %v\n", berr)
				return 1
			}
		} else {
			fmt.Fprintf(stderr, "tsugi: %v\n", err)
			return 1
		}
	}

	tasks := make([]service.TaskOut, 0, len(tasksResp.Tasks))
	for _, task := range tasksResp.Tasks {
		if project != "" && !strings.EqualFold(task.Project, project) {
			continue
		}
		tasks = append(tasks, task)
	}

	projectRank := make(map[string]int, len(projectsResp.Projects))
	projectBySlug := make(map[string]projectOut, len(projectsResp.Projects))
	for i, p := range projectsResp.Projects {
		if _, seen := projectRank[p.Slug]; !seen {
			projectRank[p.Slug] = i
		}
		projectBySlug[p.Slug] = p
	}
	statusRank := make(map[string]int, len(store.ColumnOrder))
	for i, st := range store.ColumnOrder {
		statusRank[string(st)] = i
	}

	type orderedTask struct {
		task     service.TaskOut
		boardIdx int
	}
	items := make([]orderedTask, len(tasks))
	for i, task := range tasks {
		items[i] = orderedTask{task: task, boardIdx: i}
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		ra, aKnown := projectRank[a.task.Project]
		rb, bKnown := projectRank[b.task.Project]
		if aKnown != bKnown {
			return aKnown
		}
		if aKnown {
			if ra != rb {
				return ra < rb
			}
		} else if a.task.Project != b.task.Project {
			return a.task.Project < b.task.Project
		}
		sa, aOK := statusRank[string(a.task.Status)]
		if !aOK {
			sa = len(store.ColumnOrder)
		}
		sb, bOK := statusRank[string(b.task.Status)]
		if !bOK {
			sb = len(store.ColumnOrder)
		}
		if sa != sb {
			return sa < sb
		}
		return a.boardIdx < b.boardIdx
	})

	ordered := make([]service.TaskOut, len(items))
	commentsByRef := make(map[string][]service.CommentOut, len(items))
	for i, item := range items {
		ordered[i] = item.task
		var detail taskDetailResponse
		path := "/api/tasks/" + url.PathEscape(item.task.Ref)
		if err := c.doJSON(http.MethodGet, path, nil, &detail); err != nil {
			fmt.Fprintf(stderr, "tsugi: %v\n", err)
			return 1
		}
		comments := detail.Comments
		if comments == nil {
			comments = []service.CommentOut{}
		}
		commentsByRef[item.task.Ref] = comments
	}

	var out []byte
	if format == "json" {
		if ordered == nil {
			ordered = []service.TaskOut{}
		}
		raw, err := json.MarshalIndent(exportJSONPayload{
			Tasks:    ordered,
			Comments: commentsByRef,
		}, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "tsugi: %v\n", err)
			return 1
		}
		out = append(raw, '\n')
	} else {
		out = []byte(buildMarkdown(ordered, projectBySlug, commentsByRef))
	}

	if output != "" {
		if err := writeFile(output, out); err != nil {
			fmt.Fprintf(stderr, "tsugi: %v\n", err)
			return 1
		}
		return 0
	}
	if _, err := stdout.Write(out); err != nil {
		fmt.Fprintf(stderr, "tsugi: %v\n", err)
		return 1
	}
	return 0
}

func writeFile(path string, data []byte) error {
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	return nil
}

func buildMarkdown(tasks []service.TaskOut, projects map[string]projectOut, comments map[string][]service.CommentOut) string {
	var b strings.Builder
	b.WriteString("# TsugiBoard Export\n")
	var (
		lastProject     string
		haveProject     bool
		lastStatus      string
		haveTaskInGroup bool
	)
	for _, t := range tasks {
		if !haveProject || t.Project != lastProject {
			meta, ok := projects[t.Project]
			name := t.Project
			if ok && strings.TrimSpace(meta.Name) != "" {
				name = meta.Name
			}
			archived := ""
			if ok && meta.Archived {
				archived = ", archived"
			}
			fmt.Fprintf(&b, "\n## %s (%s%s)\n", name, t.Project, archived)
			lastProject = t.Project
			haveProject = true
			lastStatus = ""
			haveTaskInGroup = false
		}
		if !haveTaskInGroup || string(t.Status) != lastStatus {
			fmt.Fprintf(&b, "\n### %s\n", t.Status)
			lastStatus = string(t.Status)
			haveTaskInGroup = true
		}
		writeMarkdownTask(&b, t, comments[t.Ref])
	}
	return b.String()
}

func writeMarkdownTask(b *strings.Builder, t service.TaskOut, comments []service.CommentOut) {
	fmt.Fprintf(b, "\n#### %s %s\n\n", t.Ref, t.Title)
	fmt.Fprintf(b, "- ID: %d\n", t.ID)
	fmt.Fprintf(b, "- Status: %s\n", t.Status)
	if t.Human {
		b.WriteString("- Human: yes\n")
	} else {
		b.WriteString("- Human: no\n")
	}
	if t.Priority != nil && strings.TrimSpace(*t.Priority) != "" {
		fmt.Fprintf(b, "- Priority: %s\n", *t.Priority)
	}
	if t.DueDate != "" {
		fmt.Fprintf(b, "- Due: %s\n", t.DueDate)
	}
	if len(t.Tags) > 0 {
		fmt.Fprintf(b, "- Tags: %s\n", strings.Join(t.Tags, ", "))
	}
	if t.URL != "" {
		fmt.Fprintf(b, "- URL: %s\n", t.URL)
	}
	if t.Escalated {
		b.WriteString("- Escalated: yes\n")
	}
	if t.ArchivedAt != nil {
		b.WriteString("- Archived: yes\n")
	}
	if t.TakenBy != "" {
		fmt.Fprintf(b, "- Taken by: %s\n", t.TakenBy)
	}
	if t.Blocked {
		b.WriteString("- Blocked: yes\n")
	}
	waits := t.WaitsOn
	if len(waits) == 0 {
		waits = t.WaitingOn
	}
	if len(waits) > 0 {
		fmt.Fprintf(b, "- Waiting on: %s\n", strings.Join(waits, ", "))
	}
	if t.Description != "" {
		b.WriteString("- Description:\n")
		desc := strings.ReplaceAll(t.Description, "\r\n", "\n")
		for _, line := range strings.Split(desc, "\n") {
			b.WriteString("    " + line + "\n")
		}
	}
	if t.Images > 0 {
		fmt.Fprintf(b, "- Images: %d\n", t.Images)
	}
	if len(comments) > 0 {
		b.WriteString("\nComments:\n")
		for _, c := range comments {
			fmt.Fprintf(b, "- **%s** (%s):\n", c.Author, c.CreatedAt.UTC().Format(time.RFC3339Nano))
			body := strings.ReplaceAll(c.Body, "\r\n", "\n")
			for _, line := range strings.Split(body, "\n") {
				b.WriteString("    " + line + "\n")
			}
		}
	}
}

func runMCP(args []string, globalServer string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	server := globalServer
	fs.StringVar(&server, "server", globalServer, "server base URL")
	pos, err := parseInterspersed(fs, args, map[string]bool{"server": true}, map[string]bool{})
	if err != nil {
		return usageError(stderr, "%v", err)
	}
	if len(pos) != 0 {
		return usageError(stderr, "mcp takes no positional arguments")
	}
	base := resolveBaseURL(server, getenv)
	mcpURL := strings.TrimRight(base, "/") + "/mcp"
	fmt.Fprintf(stdout, `TsugiBoard MCP endpoint (Streamable HTTP): %s

Claude Code:
  claude mcp add --transport http tsugi %s

Codex (~/.codex/config.toml):
  [mcp_servers.tsugi]
  url = %q

Gemini CLI (~/.gemini/settings.json):
  {
    "mcpServers": {
      "tsugi": {
        "httpUrl": %q
      }
    }
  }

Transport: Streamable HTTP at %s (no stdio mode).
`, mcpURL, mcpURL, mcpURL, mcpURL, mcpURL)
	return 0
}
