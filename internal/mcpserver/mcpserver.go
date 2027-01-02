// Package mcpserver exposes TsugiBoard's eight MCP tools over Streamable HTTP.
// Every tool is a thin adapter over internal/service so REST and MCP share the
// same visibility, toggle, waits_on, claim, and atomic-update rules.
package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"tsugi-board/internal/service"
	"tsugi-board/internal/store"
)

const handoffGuidance = "Handoff comments should use the shape: Completed / Remaining / Verified / Next step. " +
	"To escalate to a human, set status to \"review\" and escalated:true with a comment. " +
	"To hand back to an agent queue, set status to \"todo\" with a comment explaining how to resume."

const updateTaskDescription = "Atomically apply a partial task update and/or append a comment. " +
	"Mutable fields: title, description, due_date, status, tags, url, human, priority, project, waits_on, escalated, archived, blocked. " +
	"A comment may be supplied alone or alongside mutations and is saved in the same transaction as the update; " +
	"at least one mutation or a comment is required, and any refusal saves nothing. " +
	"If the task is claimed, mutating updates must pass the claim key returned by next_task or claim_task (or force:true); comment-only updates are allowed without it. " +
	handoffGuidance

// New builds the Streamable HTTP MCP handler exposing exactly the eight tools.
func New(svc *service.Service) http.Handler {
	s := mcp.NewServer(&mcp.Implementation{
		Name:    "tsugi",
		Version: "0.1.0",
	}, &mcp.ServerOptions{
		Instructions: "TsugiBoard agent board. Claims: next_task or claim_task returns a claim key; keep it and pass claim to mutating update_task calls until done. " + handoffGuidance,
	})
	registerTools(s, svc)
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
}

func schema(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	out := map[string]any{
		"type":                 "object",
		"properties":           props,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func boolProp(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

func strArrayProp(desc string) map[string]any {
	return map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "string"},
		"description": desc,
	}
}

func registerTools(s *mcp.Server, svc *service.Service) {
	s.AddTool(&mcp.Tool{
		Name: "list_projects",
		Description: "List projects in sidebar order, excluding archived projects that have no open tasks. " +
			"Each project includes slug, name, archived, and open_count (tasks not in done or closed).",
		InputSchema: schema(nil),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in struct{}
		if err := decodeArgs(req, &in); err != nil {
			return toolError(err.Error()), nil
		}
		projects, err := svc.ListProjectsSummary(ctx)
		if err != nil {
			return toolError(err.Error()), nil
		}
		return toolResult(struct {
			Projects []service.ProjectSummary `json:"projects"`
		}{Projects: projects})
	})

	s.AddTool(&mcp.Tool{
		Name: "list_tasks",
		Description: "List tasks, optionally scoped to a project and filtered with the shared filter grammar. " +
			"Done and closed tasks are excluded unless the filter explicitly asks for them " +
			"(status:done, status:closed, or status:all). Archived tasks are excluded unless the filter contains is:archived. " +
			"Hidden columns and properties are omitted.",
		InputSchema: schema(map[string]any{
			"project": strProp("Project slug (optional)."),
			"filter":  strProp("Filter expression in the shared grammar (optional)."),
		}),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in struct {
			Project string `json:"project"`
			Filter  string `json:"filter"`
		}
		if err := decodeArgs(req, &in); err != nil {
			return toolError(err.Error()), nil
		}
		tasks, err := svc.ListTasks(ctx, in.Filter, in.Project)
		if err != nil {
			return toolError(err.Error()), nil
		}
		if tasks == nil {
			tasks = []service.TaskOut{}
		}
		return toolResult(struct {
			Tasks []service.TaskOut `json:"tasks"`
		}{Tasks: tasks})
	})

	s.AddTool(&mcp.Tool{
		Name: "get_task",
		Description: "Get one task by ref (slug#number or numeric id) with its comments, waits_on refs, " +
			"and blocks refs (tasks waiting on it). Read the latest comments to see handoff state and how to resume the work. " +
			"All task refs are public slug#number form.",
		InputSchema: schema(map[string]any{
			"ref": strProp("Task reference: slug#number or numeric id."),
		}, "ref"),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in struct {
			Ref string `json:"ref"`
		}
		if err := decodeArgs(req, &in); err != nil {
			return toolError(err.Error()), nil
		}
		detail, err := svc.GetTaskDetail(ctx, service.TaskRef(in.Ref))
		if err != nil {
			return toolError(err.Error()), nil
		}
		out := struct {
			Task         service.TaskOut         `json:"task"`
			Comments     *[]service.CommentOut   `json:"comments,omitempty"`
			WaitsOn      []string                `json:"waits_on"`
			Blocks       []string                `json:"blocks"`
			StageHistory []service.StageEntryOut `json:"stage_history"`
		}{
			Task:         detail.Task,
			WaitsOn:      detail.WaitsOn,
			Blocks:       detail.Blocks,
			StageHistory: detail.StageHistory,
		}
		if out.WaitsOn == nil {
			out.WaitsOn = []string{}
		}
		if out.Blocks == nil {
			out.Blocks = []string{}
		}
		if out.StageHistory == nil {
			out.StageHistory = []service.StageEntryOut{}
		}
		if detail.Comments != nil {
			comments := detail.Comments
			out.Comments = &comments
		}
		return toolResult(out)
	})

	s.AddTool(&mcp.Tool{
		Name: "next_task",
		Description: "Claim the highest-priority eligible todo task, optionally scoped to a project. " +
			"Skips human tasks, tasks waiting on unfinished blockers, archived tasks, hidden/disabled columns, and archived projects; " +
			"taking it sets status to doing, taken_by to this MCP client name (fallback \"agent\"), and returns a claim key. " +
			"Keep the key and pass it as claim to mutating update_task calls until done. " +
			"Returns {task:null} when nothing is eligible. " + handoffGuidance,
		InputSchema: schema(map[string]any{
			"project": strProp("Project slug (optional)."),
		}),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in struct {
			Project string `json:"project"`
		}
		if err := decodeArgs(req, &in); err != nil {
			return toolError(err.Error()), nil
		}
		task, claim, err := svc.NextTaskClaim(ctx, in.Project, clientName(req))
		if errors.Is(err, service.ErrNoTask) {
			return toolResult(struct {
				Task  *service.TaskOut `json:"task"`
				Claim string           `json:"claim,omitempty"`
			}{Task: nil})
		}
		if err != nil {
			return toolError(err.Error()), nil
		}
		return toolResult(struct {
			Task  *service.TaskOut `json:"task"`
			Claim string           `json:"claim,omitempty"`
		}{Task: task, Claim: claim})
	})

	s.AddTool(&mcp.Tool{
		Name: "claim_task",
		Description: "Claim a specific todo task before working on it. Moves it to doing, sets taken_by to this MCP client name " +
			"(fallback \"agent\"), and returns {task, claim}. Refused for human-owned, waiting, archived, or non-todo tasks. " +
			"Refused while another session holds the task unless force:true takes it over. Passing the existing claim key resumes your blocked claim.",
		InputSchema: schema(map[string]any{
			"ref":   strProp("Task reference: slug#number or numeric id."),
			"claim": strProp("Optional existing claim key to resume your own blocked claim."),
			"force": boolProp("Take over another session's claim (use only when its agent left it behind)."),
		}, "ref"),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in struct {
			Ref   string `json:"ref"`
			Claim string `json:"claim"`
			Force bool   `json:"force"`
		}
		if err := decodeArgs(req, &in); err != nil {
			return toolError(err.Error()), nil
		}
		task, claim, err := svc.ClaimTask(ctx, service.TaskRef(in.Ref), clientName(req), in.Claim, in.Force)
		if err != nil {
			return toolError(err.Error()), nil
		}
		return toolResult(struct {
			Task  service.TaskOut `json:"task"`
			Claim string          `json:"claim"`
		}{Task: task, Claim: claim})
	})

	s.AddTool(&mcp.Tool{
		Name: "release_task",
		Description: "Release your claim on a task and return it to todo for another agent. Needs the claim key returned by " +
			"next_task/claim_task unless force:true. Returns {task}.",
		InputSchema: schema(map[string]any{
			"ref":   strProp("Task reference: slug#number or numeric id."),
			"claim": strProp("The claim key for this task."),
			"force": boolProp("Release any session's claim (use when the holder is gone)."),
		}, "ref"),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in struct {
			Ref   string `json:"ref"`
			Claim string `json:"claim"`
			Force bool   `json:"force"`
		}
		if err := decodeArgs(req, &in); err != nil {
			return toolError(err.Error()), nil
		}
		task, err := svc.ReleaseTask(ctx, service.TaskRef(in.Ref), clientName(req), in.Claim, in.Force)
		if err != nil {
			return toolError(err.Error()), nil
		}
		return toolResult(struct {
			Task service.TaskOut `json:"task"`
		}{Task: task})
	})

	s.AddTool(&mcp.Tool{
		Name: "add_task",
		Description: "Create a task in a project. Supports project, title, optional description, due_date (YYYY-MM-DD), tags, url, priority, " +
			"status, waits_on refs, and human flag. Disabled columns and hidden properties are rejected as tool errors.",
		InputSchema: schema(map[string]any{
			"project":     strProp("Project slug."),
			"title":       strProp("Task title."),
			"description": strProp("Optional task description."),
			"due_date":    strProp("Optional due date in YYYY-MM-DD form."),
			"tags":        strArrayProp("Optional tags."),
			"url":         strProp("Optional URL."),
			"priority":    strProp("Optional priority: P0, P1, P2, or P3."),
			"status":      strProp("Optional status: backlog, todo, doing, review, done, or closed."),
			"waits_on":    strArrayProp("Optional refs of tasks in the same project that block this task."),
			"human":       boolProp("Whether this task is for a human only."),
		}, "project", "title"),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in struct {
			Project     string           `json:"project"`
			Title       string           `json:"title"`
			Description string           `json:"description"`
			DueDate     string           `json:"due_date"`
			Tags        []string         `json:"tags"`
			URL         string           `json:"url"`
			Priority    *string          `json:"priority"`
			Status      store.TaskStatus `json:"status"`
			WaitsOn     []string         `json:"waits_on"`
			Human       bool             `json:"human"`
		}
		if err := decodeArgs(req, &in); err != nil {
			return toolError(err.Error()), nil
		}
		out, err := svc.CreateTask(ctx, service.CreateInput{
			Project:     in.Project,
			Title:       in.Title,
			Description: in.Description,
			DueDate:     in.DueDate,
			Tags:        in.Tags,
			URL:         in.URL,
			Priority:    in.Priority,
			Status:      in.Status,
			Human:       in.Human,
			WaitsOn:     in.WaitsOn,
		}, clientName(req))
		if err != nil {
			return toolError(err.Error()), nil
		}
		return toolResult(out)
	})

	s.AddTool(&mcp.Tool{
		Name:        "update_task",
		Description: updateTaskDescription,
		InputSchema: schema(map[string]any{
			"ref":         strProp("Task reference: slug#number or numeric id."),
			"title":       strProp("Optional new title."),
			"description": strProp("Optional new description."),
			"due_date":    strProp("Optional due date YYYY-MM-DD, or empty string to clear."),
			"status":      strProp("Optional new status: backlog, todo, doing, review, done, or closed."),
			"tags":        strArrayProp("Optional replacement tags."),
			"url":         strProp("Optional new URL."),
			"human":       boolProp("Optional human-only flag."),
			"priority":    strProp("Optional priority: P0, P1, P2, P3, or empty string to clear."),
			"project":     strProp("Optional target project slug."),
			"waits_on":    strArrayProp("Optional replacement waits_on refs."),
			"escalated":   boolProp("Whether the task is escalated to a human."),
			"archived":    boolProp("True archives the task (hidden from board/search/default lists); false restores it."),
			"blocked":     boolProp("Mark a claimed task blocked (requires the claim key)."),
			"claim":       strProp("Claim key for mutating a claimed task (or empty when not claimed)."),
			"force":       boolProp("Override a claim without its key (use sparingly; ends nothing by itself)."),
			"comment":     strProp("Optional comment saved atomically with the update (max 16 KiB, non-empty when present)."),
		}, "ref"),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in struct {
			Ref         string            `json:"ref"`
			Title       *string           `json:"title"`
			Description *string           `json:"description"`
			DueDate     *string           `json:"due_date"`
			Status      *store.TaskStatus `json:"status"`
			Tags        *[]string         `json:"tags"`
			URL         *string           `json:"url"`
			Human       *bool             `json:"human"`
			Priority    *string           `json:"priority"`
			Project     *string           `json:"project"`
			WaitsOn     *[]string         `json:"waits_on"`
			Escalated   *bool             `json:"escalated"`
			Archived    *bool             `json:"archived"`
			Blocked     *bool             `json:"blocked"`
			Claim       string            `json:"claim"`
			Force       bool              `json:"force"`
			Comment     *string           `json:"comment"`
		}
		if err := decodeArgs(req, &in); err != nil {
			return toolError(err.Error()), nil
		}
		out, err := svc.UpdateTask(ctx, service.TaskRef(in.Ref), service.Patch{
			Title:       in.Title,
			Description: in.Description,
			DueDate:     in.DueDate,
			Status:      in.Status,
			Tags:        in.Tags,
			URL:         in.URL,
			Human:       in.Human,
			Priority:    in.Priority,
			Project:     in.Project,
			WaitsOn:     in.WaitsOn,
			Escalated:   in.Escalated,
			Archived:    in.Archived,
			Blocked:     in.Blocked,
			Claim:       in.Claim,
			Force:       in.Force,
		}, in.Comment, clientName(req))
		if err != nil {
			return toolError(err.Error()), nil
		}
		return toolResult(out)
	})
}

func decodeArgs(req *mcp.CallToolRequest, dst any) error {
	raw := []byte("{}")
	if req != nil && req.Params != nil && len(bytes.TrimSpace(req.Params.Arguments)) > 0 {
		raw = req.Params.Arguments
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("invalid tool arguments: trailing data")
	}
	return nil
}

func clientName(req *mcp.CallToolRequest) string {
	if req != nil {
		if info := req.ClientInfo(); info != nil {
			if name := strings.TrimSpace(info.Name); name != "" {
				return name
			}
		}
	}
	return "agent"
}

func toolResult(v any) (*mcp.CallToolResult, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(b)}},
		StructuredContent: v,
	}, nil
}

func toolError(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: msg}},
		IsError: true,
	}
}
