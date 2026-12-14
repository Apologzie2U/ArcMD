package agentmcp

import (
	"encoding/json"
	"testing"
)

func TestResolveMCPToolCallDocComments(t *testing.T) {
	cases := []struct {
		name       string
		args       string
		wantAction string
		check      func(t *testing.T, p map[string]any)
	}{
		{
			"list",
			`{"op":"list","space":"Work","status":"open","limit":20}`,
			"doc.comments.list",
			func(t *testing.T, p map[string]any) {
				if _, leaked := p["op"]; leaked {
					t.Fatalf("outer op leaked: %v", p)
				}
				if p["status"] != "open" || p["space"] != "Work" {
					t.Fatalf("unexpected params: %v", p)
				}
			},
		},
		{
			"create",
			`{"op":"create","path":"Note.md","quote":"target","line":2,"body":"fix this"}`,
			"doc.comments.create",
			func(t *testing.T, p map[string]any) {
				if p["quote"] != "target" || p["body"] != "fix this" {
					t.Fatalf("unexpected create params: %v", p)
				}
			},
		},
		{
			"reply",
			`{"op":"reply","path":"Note.md","threadId":"t1","body":"reply text"}`,
			"doc.comments.reply",
			func(t *testing.T, p map[string]any) {
				if p["threadId"] != "t1" || p["body"] != "reply text" {
					t.Fatalf("unexpected reply params: %v", p)
				}
			},
		},
		{
			"edit",
			`{"op":"edit","path":"Note.md","threadId":"t1","replyId":"r1","body":"updated"}`,
			"doc.comments.edit",
			func(t *testing.T, p map[string]any) {
				if p["replyId"] != "r1" || p["body"] != "updated" {
					t.Fatalf("unexpected edit params: %v", p)
				}
			},
		},
		{
			"resolve",
			`{"op":"resolve","path":"Note.md","threadIds":["t1","t2"]}`,
			"doc.comments.resolve",
			func(t *testing.T, p map[string]any) {
				ids, ok := p["threadIds"].([]any)
				if !ok || len(ids) != 2 {
					t.Fatalf("unexpected threadIds: %v", p)
				}
			},
		},
		{
			"reopen",
			`{"op":"reopen","path":"Note.md","threadId":"t1"}`,
			"doc.comments.reopen",
			func(t *testing.T, p map[string]any) {
				if p["threadId"] != "t1" {
					t.Fatalf("unexpected threadId: %v", p)
				}
			},
		},
		{
			"delete",
			`{"op":"delete","path":"Note.md","threadId":"t1","replyId":"r1"}`,
			"doc.comments.delete",
			func(t *testing.T, p map[string]any) {
				if p["replyId"] != "r1" {
					t.Fatalf("unexpected replyId: %v", p)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			action, params, toolErr, rpcErr := resolveMCPToolCall("doc_comments", json.RawMessage(tc.args))
			if toolErr != nil || rpcErr != nil {
				t.Fatalf("resolve failed: toolErr=%v rpcErr=%v", toolErr, rpcErr)
			}
			if action != tc.wantAction {
				t.Fatalf("want action %q, got %q", tc.wantAction, action)
			}
			var decoded map[string]any
			if err := json.Unmarshal(params, &decoded); err != nil {
				t.Fatal(err)
			}
			tc.check(t, decoded)
		})
	}
}
