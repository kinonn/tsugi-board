package filter_test

import (
	"reflect"
	"testing"
	"time"

	"tsugi-board/internal/filter"
	"tsugi-board/internal/store"
)

func strptr(s string) *string { return &s }

func settingsWithHidden(props ...string) store.Settings {
	s := store.DefaultSettings()
	s.HiddenProperties = props
	return s
}

func billingTask() store.TaskView {
	return store.TaskView{
		Task: store.Task{
			ID:          42,
			ProjectID:   1,
			Number:      12,
			Title:       "Fix billing webhook",
			Description: "Handle literal tag:bug mention",
			URL:         "https://example.test/billing",
			Status:      store.StatusTodo,
			Tags:        []string{"billing", "needs review"},
			Priority:    strptr("P1"),
			WaitsOn:     []int64{99},
			CreatedAt:   time.Date(2026, 11, 5, 10, 0, 0, 0, time.Local),
			UpdatedAt:   time.Date(2026, 11, 6, 10, 0, 0, 0, time.Local),
			ProjectSlug: "api",
		},
		ProjectSlug:  "api",
		CommentCount: 3,
		ImageCount:   2,
	}
}

func billingComments() []store.Comment {
	return []store.Comment{
		{ID: 1, TaskID: 42, Body: "first comment", Author: "agent"},
		{ID: 2, TaskID: 42, Body: "second mentions billing", Author: "human"},
		{ID: 3, TaskID: 42, Body: "third uniquecommentword", Author: "agent"},
	}
}

func otherTask() store.TaskView {
	return store.TaskView{
		Task: store.Task{
			ID:          7,
			ProjectID:   1,
			Number:      13,
			Title:       "Write docs",
			Description: "",
			URL:         "",
			Status:      store.StatusDone,
			Tags:        nil,
			Priority:    nil, // unset counts as P2 when priority is enabled
			Human:       true,
			CreatedAt:   time.Date(2026, 11, 4, 10, 0, 0, 0, time.Local),
			UpdatedAt:   time.Date(2026, 1, 15, 10, 0, 0, 0, time.Local),
			ProjectSlug: "api",
		},
		ProjectSlug:  "api",
		CommentCount: 0,
		ImageCount:   0,
	}
}

func urgentTask() store.TaskView {
	return store.TaskView{
		Task: store.Task{
			ID:          9,
			ProjectID:   2,
			Number:      3,
			Title:       "Outage",
			Description: "",
			URL:         "https://ops.example.test",
			Status:      store.StatusDoing,
			Tags:        []string{"bug"},
			Priority:    strptr("P0"),
			Escalated:   true,
			WaitsOn:     []int64{42, 99},
			CreatedAt:   time.Date(2026, 1, 30, 10, 0, 0, 0, time.Local),
			UpdatedAt:   time.Date(2026, 2, 1, 10, 0, 0, 0, time.Local),
			ProjectSlug: "ops",
		},
		ProjectSlug:  "ops",
		CommentCount: 1,
		ImageCount:   5,
	}
}

func urgentComments() []store.Comment {
	return []store.Comment{{ID: 4, TaskID: 9, Body: "only comment", Author: "human"}}
}

func plainTask() store.TaskView {
	return store.TaskView{
		Task: store.Task{
			ID:          11,
			ProjectID:   3,
			Number:      1,
			Title:       "foo:bar in title",
			Status:      store.StatusBacklog,
			CreatedAt:   time.Date(2026, 10, 1, 10, 0, 0, 0, time.Local),
			UpdatedAt:   time.Date(2026, 10, 2, 10, 0, 0, 0, time.Local),
			ProjectSlug: "misc",
		},
		ProjectSlug: "misc",
	}
}

func TestParse(t *testing.T) {
	cases := []struct {
		name string
		q    string
		want filter.Expr
	}{
		{
			name: "whitespace AND and negation",
			q:    "tag:billing -status:done",
			want: filter.Expr{Terms: []filter.Term{
				{Negated: false, Qualifier: "tag", Value: "billing"},
				{Negated: true, Qualifier: "status", Value: "done"},
			}},
		},
		{
			name: "quoted qualifier value phrase",
			q:    `tag:"needs review"`,
			want: filter.Expr{Terms: []filter.Term{
				{Negated: false, Qualifier: "tag", Value: "needs review"},
			}},
		},
		{
			name: "quoted whole term is literal plain text",
			q:    `"tag:bug"`,
			want: filter.Expr{Terms: []filter.Term{
				{Negated: false, Qualifier: "", Value: "tag:bug"},
			}},
		},
		{
			name: "unknown qualifier is plain text",
			q:    "foo:bar",
			want: filter.Expr{Terms: []filter.Term{
				{Negated: false, Qualifier: "", Value: "foo:bar"},
			}},
		},
		{
			name: "negated predicate",
			q:    "-is:human",
			want: filter.Expr{Terms: []filter.Term{
				{Negated: true, Qualifier: "is", Value: "human"},
			}},
		},
		{
			name: "operators and ranges stay in term value",
			q:    "comments:>2 images:1..3",
			want: filter.Expr{Terms: []filter.Term{
				{Negated: false, Qualifier: "comments", Value: ">2"},
				{Negated: false, Qualifier: "images", Value: "1..3"},
			}},
		},
		{
			name: "empty query",
			q:    "   ",
			want: filter.Expr{Terms: []filter.Term{}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := filter.Parse(tc.q)
			if err != nil {
				t.Fatalf("Parse(%q) error: %v", tc.q, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Parse(%q) = %#v, want %#v", tc.q, got, tc.want)
			}
		})
	}

	if _, err := filter.Parse(`"unterminated`); err == nil {
		t.Fatal("Parse(unterminated quote) error = nil, want error")
	}
}

func TestMatchDocumentedExamples(t *testing.T) {
	type tc struct {
		name       string
		query      string
		task       store.TaskView
		comments   []store.Comment
		images     int
		settings   store.Settings
		unresolved map[int64]bool
		want       bool
	}

	billing := billingTask()
	other := otherTask()
	urgent := urgentTask()
	plain := plainTask()
	base := store.DefaultSettings()

	cases := []tc{
		{name: "tag and negated status match", query: "tag:billing -status:done", task: billing, comments: billingComments(), want: true},
		{name: "tag and negated status miss", query: "tag:billing -status:done", task: other, want: false},
		{name: "quoted tag with space", query: `tag:"needs review"`, task: billing, want: true},
		{name: "quoted tag with space miss", query: `tag:"needs review"`, task: urgent, want: false},

		{name: "is waiting with unresolved blocker", query: "is:waiting", task: billing, comments: billingComments(), unresolved: map[int64]bool{99: true}, want: true},
		{name: "is waiting with resolved blocker", query: "is:waiting", task: billing, comments: billingComments(), unresolved: map[int64]bool{99: false}, want: false},
		{name: "is waiting with no blockers listed", query: "is:waiting", task: other, unresolved: map[int64]bool{99: true}, want: false},
		{name: "is waiting without blocker set conservatively sees waits_on", query: "is:waiting", task: billing, comments: billingComments(), want: true},

		{name: "negated human on non human", query: "-is:human", task: billing, comments: billingComments(), want: true},
		{name: "negated human on human", query: "-is:human", task: other, want: false},

		{name: "priority range upper bound matches P1", query: "priority:<=P1", task: billing, comments: billingComments(), want: true},
		{name: "priority range upper bound matches P0", query: "priority:<=P1", task: urgent, comments: urgentComments(), want: true},
		{name: "priority range upper bound unset is P2", query: "priority:<=P1", task: other, want: false},
		{name: "unset priority equals P2", query: "priority:P2", task: other, want: true},
		{name: "priority equality", query: "priority:P1", task: billing, comments: billingComments(), want: true},
		{name: "priority range", query: "priority:P1..P2", task: other, want: true},
		{name: "priority disabled matches nothing", query: "priority:P1", task: billing, comments: billingComments(), settings: func() store.Settings { s := base; s.PriorityEnabled = false; return s }(), want: false},
		{name: "negated priority disabled still matches nothing", query: "-priority:P1", task: billing, comments: billingComments(), settings: func() store.Settings { s := base; s.PriorityEnabled = false; return s }(), want: false},

		{name: "comments greater than 2", query: "comments:>2", task: billing, comments: billingComments(), want: true},
		{name: "comments greater than 2 miss", query: "comments:>2", task: urgent, comments: urgentComments(), want: false},
		{name: "counts from TaskView fallback", query: "comments:3", task: billing, want: true},

		{name: "images range inside", query: "images:1..3", task: billing, comments: billingComments(), images: 2, want: true},
		{name: "images range miss", query: "images:1..3", task: urgent, comments: urgentComments(), images: 5, want: false},
		{name: "images range lower boundary", query: "images:1..3", task: urgent, comments: urgentComments(), images: 1, want: true},
		{name: "images range upper boundary", query: "images:1..3", task: urgent, comments: urgentComments(), images: 3, want: true},
		{name: "images equality", query: "images:2", task: billing, comments: billingComments(), images: 2, want: true},

		{name: "public id ref", query: "id:api#12", task: billing, comments: billingComments(), want: true},
		{name: "public id ref other project", query: "id:api#12", task: urgent, comments: urgentComments(), want: false},
		{name: "global id", query: "id:42", task: billing, comments: billingComments(), want: true},
		{name: "per project number", query: "id:12", task: billing, comments: billingComments(), want: true},
		{name: "project scoped number", query: "project:api id:12", task: billing, comments: billingComments(), want: true},
		{name: "project scoped number miss", query: "project:api id:12", task: other, want: false},

		{name: "quoted qualifier-looking text is literal", query: `"tag:bug"`, task: billing, comments: billingComments(), want: true},
		{name: "quoted qualifier-looking text not a tag filter", query: `"tag:bug"`, task: urgent, comments: urgentComments(), want: false},
		{name: "unknown qualifier treated as plain text match", query: "foo:bar", task: plain, want: true},
		{name: "unknown qualifier treated as plain text miss", query: "foo:bar", task: billing, comments: billingComments(), want: false},

		{name: "has url match", query: "has:url", task: billing, comments: billingComments(), want: true},
		{name: "has url miss", query: "has:url", task: other, want: false},
		{name: "no tags match", query: "no:tags", task: other, want: true},
		{name: "no tags miss", query: "no:tags", task: billing, comments: billingComments(), want: false},
		{name: "has description", query: "has:description", task: billing, comments: billingComments(), want: true},
		{name: "no description", query: "no:description", task: other, want: true},
		{name: "has priority", query: "has:priority", task: billing, comments: billingComments(), want: true},
		{name: "no priority", query: "no:priority", task: other, want: true},
		{name: "has comments", query: "has:comments", task: billing, comments: billingComments(), want: true},
		{name: "no comments", query: "no:comments", task: other, want: true},
		{name: "has images", query: "has:images", task: billing, comments: billingComments(), images: 2, want: true},
		{name: "no images", query: "no:images", task: other, want: true},

		{name: "created calendar day", query: "created:2026-11-05", task: billing, comments: billingComments(), want: true},
		{name: "created calendar day miss", query: "created:2026-11-05", task: urgent, comments: urgentComments(), want: false},
		{name: "updated before date", query: "updated:<2026-01-31", task: other, want: true},
		{name: "updated before date miss", query: "updated:<2026-01-31", task: billing, comments: billingComments(), want: false},
		{name: "updated on date", query: "updated:2026-01-15", task: other, want: true},
		{name: "created date range inclusive", query: "created:2026-11-01..2026-11-05", task: billing, comments: billingComments(), want: true},
		{name: "created date range miss", query: "created:2026-11-01..2026-11-04", task: billing, comments: billingComments(), want: false},
		{name: "created greater or equal", query: "created:>=2026-11-05", task: billing, comments: billingComments(), want: true},
		{name: "updated less or equal includes whole day", query: "updated:<=2026-01-15", task: other, want: true},
		{name: "updated greater excludes boundary day", query: "updated:>2026-01-15", task: other, want: false},

		{name: "title substring case insensitive", query: "title:WEBHOOK", task: billing, comments: billingComments(), want: true},
		{name: "description substring", query: "description:literal", task: billing, comments: billingComments(), want: true},
		{name: "url substring", query: "url:example.test", task: billing, comments: billingComments(), want: true},
		{name: "comment substring", query: "comment:billing", task: billing, comments: billingComments(), want: true},
		{name: "comment substring miss", query: "comment:missing", task: billing, comments: billingComments(), want: false},
		{name: "status todo", query: "status:todo", task: billing, comments: billingComments(), want: true},
		{name: "status done", query: "status:done", task: other, want: true},
		{name: "status all accepted", query: "status:all", task: urgent, comments: urgentComments(), want: true},
		{name: "status unknown misses", query: "status:nowhere", task: billing, comments: billingComments(), want: false},
		{name: "project slug", query: "project:api", task: billing, comments: billingComments(), want: true},
		{name: "project slug case insensitive", query: "project:API", task: billing, comments: billingComments(), want: true},
		{name: "project slug miss", query: "project:ops", task: billing, comments: billingComments(), want: false},
		{name: "is escalated", query: "is:escalated", task: urgent, comments: urgentComments(), want: true},
		{name: "is escalated miss", query: "is:escalated", task: billing, comments: billingComments(), want: false},

		{name: "negated tag on non matching", query: "-tag:billing", task: urgent, comments: urgentComments(), want: true},
		{name: "negated tag on matching", query: "-tag:billing", task: billing, comments: billingComments(), want: false},
		{name: "negated plain text", query: "-webhook", task: billing, comments: billingComments(), want: false},

		{name: "plain text searches title", query: "webhook", task: billing, comments: billingComments(), want: true},
		{name: "plain text searches description", query: "literal", task: billing, comments: billingComments(), want: true},
		{name: "plain text searches tags", query: "review", task: billing, comments: billingComments(), want: true},
		{name: "plain text searches comments", query: "uniquecommentword", task: billing, comments: billingComments(), want: true},
		{name: "plain text case insensitive", query: "WEBHOOK", task: billing, comments: billingComments(), want: true},
		{name: "plain text miss", query: "absentword", task: billing, comments: billingComments(), want: false},
		{name: "empty query matches", query: "", task: other, want: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			settings := c.settings
			if reflect.DeepEqual(settings, store.Settings{}) {
				settings = base
			}
			expr, err := filter.Parse(c.query)
			if err != nil {
				t.Fatalf("Parse(%q): %v", c.query, err)
			}
			var got bool
			if c.unresolved != nil {
				got = filter.Match(expr, c.task, c.comments, c.images, settings, c.unresolved)
			} else {
				got = filter.Match(expr, c.task, c.comments, c.images, settings)
			}
			if got != c.want {
				t.Fatalf("Match(%q) = %v, want %v", c.query, got, c.want)
			}
		})
	}
}

func TestMatchHiddenProperties(t *testing.T) {
	billing := billingTask()
	comments := billingComments()
	urgent := urgentTask()
	urgentComments := urgentComments()

	cases := []struct {
		name     string
		query    string
		task     store.TaskView
		comments []store.Comment
		images   int
		hidden   []string
		want     bool
	}{
		{name: "hidden tags blocks tag qualifier", query: "tag:bug", task: urgent, comments: urgentComments, images: 5, hidden: []string{"tags"}, want: false},
		{name: "hidden tags blocks negated tag qualifier", query: "-tag:bug", task: urgent, comments: urgentComments, images: 5, hidden: []string{"tags"}, want: false},
		{name: "hidden tags blocks has tags", query: "has:tags", task: urgent, comments: urgentComments, images: 5, hidden: []string{"tags"}, want: false},
		{name: "hidden tags blocks no tags", query: "no:tags", task: urgent, comments: urgentComments, images: 5, hidden: []string{"tags"}, want: false},
		{name: "hidden tags removed from plain text", query: "needs review", task: billing, comments: comments, images: 2, hidden: []string{"tags"}, want: false},
		{name: "visible tags match plain text", query: "needs review", task: billing, comments: comments, images: 2, want: true},

		{name: "hidden description blocks qualifier", query: "description:literal", task: billing, comments: comments, images: 2, hidden: []string{"description"}, want: false},
		{name: "hidden description blocks plain text", query: "tag:bug", task: billing, comments: comments, images: 2, hidden: []string{"description"}, want: false},
		{name: "hidden description blocks has description", query: "has:description", task: billing, comments: comments, images: 2, hidden: []string{"description"}, want: false},
		{name: "hidden description blocks no description", query: "no:description", task: otherTask(), hidden: []string{"description"}, want: false},

		{name: "hidden url blocks qualifier", query: "url:example.test", task: billing, comments: comments, images: 2, hidden: []string{"url"}, want: false},
		{name: "hidden url blocks has url", query: "has:url", task: billing, comments: comments, images: 2, hidden: []string{"url"}, want: false},
		{name: "hidden url blocks no url", query: "no:url", task: otherTask(), hidden: []string{"url"}, want: false},

		{name: "hidden comments blocks comment qualifier", query: "comment:billing", task: billing, comments: comments, images: 2, hidden: []string{"comments"}, want: false},
		{name: "hidden comments blocks count qualifier", query: "comments:>0", task: billing, comments: comments, images: 2, hidden: []string{"comments"}, want: false},
		{name: "hidden comments blocks has comments", query: "has:comments", task: billing, comments: comments, images: 2, hidden: []string{"comments"}, want: false},
		{name: "hidden comments blocks no comments", query: "no:comments", task: otherTask(), hidden: []string{"comments"}, want: false},
		{name: "hidden comments removed from plain text", query: "uniquecommentword", task: billing, comments: comments, images: 2, hidden: []string{"comments"}, want: false},

		{name: "hidden images blocks count qualifier", query: "images:1..3", task: billing, comments: comments, images: 2, hidden: []string{"images"}, want: false},
		{name: "hidden images blocks has images", query: "has:images", task: billing, comments: comments, images: 2, hidden: []string{"images"}, want: false},
		{name: "hidden images blocks no images", query: "no:images", task: otherTask(), hidden: []string{"images"}, want: false},

		{name: "priority disabled blocks has priority", query: "has:priority", task: billing, comments: comments, images: 2, hidden: nil, want: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			settings := settingsWithHidden(c.hidden...)
			if c.name == "priority disabled blocks has priority" {
				settings.PriorityEnabled = false
				c.want = false
			}
			expr, err := filter.Parse(c.query)
			if err != nil {
				t.Fatalf("Parse(%q): %v", c.query, err)
			}
			got := filter.Match(expr, c.task, c.comments, c.images, settings)
			if got != c.want {
				t.Fatalf("Match(%q) with hidden %v = %v, want %v", c.query, c.hidden, got, c.want)
			}
		})
	}
}

func TestDueDateQualifier(t *testing.T) {
	settings := store.DefaultSettings()
	dated := func(due string) store.TaskView {
		tv := billingTask()
		tv.DueDate = due
		return tv
	}
	withDue := dated("2027-01-15")
	noDue := dated("")

	cases := []struct {
		query string
		task  store.TaskView
		want  bool
	}{
		{query: "due:2027-01-15", task: withDue, want: true},
		{query: "due:2027-01-16", task: withDue, want: false},
		{query: "due:<2027-02-01", task: withDue, want: true},
		{query: "due:<=2027-01-15", task: withDue, want: true},
		{query: "due:>2027-01-15", task: withDue, want: false},
		{query: "due:>=2027-01-15", task: withDue, want: true},
		{query: "due:2027-01-01..2027-01-31", task: withDue, want: true},
		{query: "due:2027-02-01..2027-02-28", task: withDue, want: false},
		{query: "due:<2027-02-01", task: noDue, want: false},
		{query: "-due:<2027-02-01", task: noDue, want: true},
		{query: "has:due", task: withDue, want: true},
		{query: "has:due", task: noDue, want: false},
		{query: "no:due", task: noDue, want: true},
		{query: "no:due", task: withDue, want: false},
	}
	for _, c := range cases {
		expr, err := filter.Parse(c.query)
		if err != nil {
			t.Fatalf("Parse(%q): %v", c.query, err)
		}
		if got := filter.Match(expr, c.task, nil, 0, settings); got != c.want {
			t.Errorf("Match(%q) = %v, want %v", c.query, got, c.want)
		}
	}
}

func TestIsArchivedQualifier(t *testing.T) {
	settings := store.DefaultSettings()
	archived := billingTask()
	archived.ArchivedAt = time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	active := billingTask()
	cases := []struct {
		query string
		task  store.TaskView
		want  bool
	}{
		{query: "is:archived", task: archived, want: true},
		{query: "is:archived", task: active, want: false},
		{query: "-is:archived", task: active, want: true},
		{query: "project:api is:archived", task: archived, want: true},
	}
	for _, c := range cases {
		expr, err := filter.Parse(c.query)
		if err != nil {
			t.Fatalf("Parse(%q): %v", c.query, err)
		}
		if got := filter.Match(expr, c.task, nil, 0, settings); got != c.want {
			t.Errorf("Match(%q) = %v, want %v", c.query, got, c.want)
		}
	}
}

func TestIsClaimedAndBlockedQualifiers(t *testing.T) {
	settings := store.DefaultSettings()
	claimed := billingTask()
	claimed.ClaimKey = "secret"
	claimed.Blocked = true
	unclaimed := billingTask()
	cases := []struct {
		query string
		task  store.TaskView
		want  bool
	}{
		{query: "is:claimed", task: claimed, want: true},
		{query: "is:claimed", task: unclaimed, want: false},
		{query: "is:blocked", task: claimed, want: true},
		{query: "is:blocked", task: unclaimed, want: false},
		{query: "is:claimed is:blocked", task: claimed, want: true},
		{query: "-is:blocked", task: unclaimed, want: true},
	}
	for _, c := range cases {
		expr, err := filter.Parse(c.query)
		if err != nil {
			t.Fatalf("Parse(%q): %v", c.query, err)
		}
		if got := filter.Match(expr, c.task, nil, 0, settings); got != c.want {
			t.Errorf("Match(%q) = %v, want %v", c.query, got, c.want)
		}
	}
}
