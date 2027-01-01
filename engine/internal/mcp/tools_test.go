package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func mixedSnapshot() domain.EngineSnapshot {
	return domain.EngineSnapshot{
		Threads:        []domain.Thread{{ThreadID: "bound"}, {ThreadID: "sibling"}},
		Projects:       []domain.Project{{ProjectID: "sibling-project", WorkspaceRoot: "private-path"}},
		Harnesses:      []domain.HarnessProfile{{ID: "private-harness", Args: []string{"secret"}}},
		CheckTemplates: []string{"unit"},
		Selected: &domain.ThreadDetail{
			Thread:         domain.Thread{ThreadID: "bound", Title: "title"},
			Runs:           []domain.Run{{Instruction: "private-instruction"}},
			Interactions:   []domain.Interaction{{PayloadJSON: "private-payload"}},
			Revisions:      []domain.Revision{{ThreadID: "bound", RevisionID: "rev", ContentDigest: hash}, {ThreadID: "sibling", RevisionID: "foreign"}},
			Checks:         []domain.Check{{RevisionID: "rev", CheckID: "check"}, {RevisionID: "foreign", CheckID: "private-check"}},
			Decisions:      []domain.Decision{{RevisionID: "rev", DecisionID: "decision"}, {RevisionID: "foreign", DecisionID: "private-decision"}},
			Deliveries:     []domain.Delivery{{ThreadID: "bound", RevisionID: "rev", DeliveryID: "receipt"}, {ThreadID: "sibling", RevisionID: "rev", DeliveryID: "private-receipt"}},
			AllowedActions: []string{"capture_revision"},
			Blockers:       []string{"busy"},
		},
	}
}

const checkArgs = `{"revision_id":"rev","expected_revision_digest":"` + hash + `","check_name":"unit"}`
const diffArgs = `{"revision_id":"rev","content_digest":"` + hash + `","cursor":"a+b"}`

func TestBoundToolsOverStdio(t *testing.T) {
	c := &clientStub{snap: mixedSnapshot()}
	got := exchange(t, c, call("stage_revision", "{}"), call("run_check", checkArgs),
		call("get_thread_status", "{}"), call("get_revision_diff", diffArgs))
	want := []any{"stage:bound",
		domain.StartCheckInput{ThreadID: "bound", RevisionID: "rev", ExpectedRevisionDigest: hash, CheckName: "unit"},
		"snapshot:bound", "snapshot:bound",
		domain.DiffRequest{ThreadID: "bound", RevisionID: "rev", ContentDigest: hash, Cursor: "a+b"},
	}
	if len(got) != 4 || !reflect.DeepEqual(c.calls, want) {
		t.Fatalf("replies=%d, calls=%+v", len(got), c.calls)
	}
	var rev domain.Revision
	var check domain.Check
	var diff domain.RevisionDiff
	if json.Unmarshal([]byte(got[0].text(t, false)), &rev) != nil || rev.ThreadID != "bound" || rev.RevisionID != "rev" || rev.ContentDigest != hash ||
		json.Unmarshal([]byte(got[1].text(t, false)), &check) != nil || check.CheckID != "check" || check.Status != domain.CheckStatusRunning ||
		json.Unmarshal([]byte(got[3].text(t, false)), &diff) != nil || diff.NextCursor != "next" || len(diff.Files) != 1 || diff.Files[0].Patch != "+one\n+two" {
		t.Fatalf("rev=%+v check=%+v diff=%+v", rev, check, diff)
	}
	status := got[2].text(t, false)
	var fields map[string]json.RawMessage
	expected := map[string]string{
		"thread": `"thread_id":"bound"`, "revisions": `"revision_id":"rev"`, "checks": `"check_id":"check"`,
		"decisions": `"decision_id":"decision"`, "deliveries": `"delivery_id":"receipt"`,
		"allowed_actions": `"capture_revision"`, "blockers": `"busy"`, "check_templates": `"unit"`,
	}
	if json.Unmarshal([]byte(status), &fields) != nil || len(fields) != len(expected) {
		t.Fatalf("wrong status fields: %s", status)
	}
	for key, value := range expected {
		if !strings.Contains(string(fields[key]), value) {
			t.Fatalf("missing %s in %s", key, status)
		}
	}
	for _, secret := range []string{"sibling", "foreign", "private", "secret"} {
		if strings.Contains(status, secret) {
			t.Fatalf("unscoped status: %s", status)
		}
	}
}

func TestRejectCrossWork(t *testing.T) {
	for _, scenario := range []string{"foreign revision", "wrong selection", "missing selection"} {
		t.Run(scenario, func(t *testing.T) {
			c := &clientStub{snap: mixedSnapshot()}
			args := diffArgs
			switch scenario {
			case "foreign revision":
				args = strings.Replace(args, `"rev"`, `"foreign"`, 1)
			case "wrong selection":
				c.snap.Selected.Thread.ThreadID = "sibling"
			case "missing selection":
				c.snap.Selected = nil
			}
			got := exchange(t, c, call("get_revision_diff", args))
			if len(got) != 1 || !strings.Contains(got[0].text(t, true), `"code":"NOT_FOUND"`) ||
				!reflect.DeepEqual(c.calls, []any{"snapshot:bound"}) {
				t.Fatalf("unexpected replies or calls: %+v %v", got, c.calls)
			}
		})
	}
}

func TestRejectToolsAndArgumentsBeforeDispatch(t *testing.T) {
	c := &clientStub{}
	var lines []string
	for _, name := range []string{"approve", "deliver", "decide_interaction", "record_decision", "unknown"} {
		lines = append(lines, call(name, "{}"))
	}
	forbidden := len(lines)
	lines = append(lines,
		call("stage_revision", `{"thread_id":"sibling"}`),
		call("get_thread_status", `{"extra":true}`),
		call("run_check", strings.Replace(checkArgs, "}", `,"command":"any"}`, 1)),
		call("get_revision_diff", strings.Replace(diffArgs, "}", `,"thread_id":"sibling"}`, 1)),
		call("run_check", strings.Replace(checkArgs, hash, strings.ToUpper(hash), 1)),
		call("run_check", strings.Replace(checkArgs, "unit", "  ", 1)),
		call("run_check", strings.Replace(checkArgs, "revision_id", "Revision_ID", 1)),
		call("run_check", `{}`),
		call("get_revision_diff", strings.Replace(diffArgs, hash, "bad", 1)),
		call("get_revision_diff", strings.Replace(diffArgs, `"a+b"`, "null", 1)),
		call("stage_revision", "null"), call("get_thread_status", "[]"),
	)
	got := exchange(t, c, lines...)
	if len(got) != len(lines) || len(c.calls) != 0 {
		t.Fatalf("replies=%d, calls=%+v", len(got), c.calls)
	}
	for i, r := range got {
		code := -32602
		if i < forbidden {
			code = -32601
		}
		if r.Error == nil || r.Error.Code != code {
			t.Fatalf("request %s got %+v", lines[i], r)
		}
	}
}

func TestInvalidToolArgumentsExplainTheField(t *testing.T) {
	cases := []struct {
		args string
		want string
	}{
		{call("stage_revision", `{"thread_id":"sibling"}`), `unknown argument "thread_id"`},
		{call("get_thread_status", `{"extra":true}`), `unknown argument "extra"`},
		{call("run_check", strings.Replace(checkArgs, `"rev"`, `1`, 1)), `argument "revision_id" must be a string`},
		{call("run_check", strings.Replace(checkArgs, `"unit"`, `"  "`, 1)), `required argument "check_name" must not be blank`},
		{call("run_check", strings.Replace(checkArgs, `,"check_name":"unit"`, ``, 1)), `missing required argument "check_name"`},
		{call("run_check", strings.Replace(checkArgs, hash, strings.ToUpper(hash), 1)), `argument "expected_revision_digest" must be a 64-character lowercase hex digest`},
		{call("get_revision_diff", `[]`), `arguments must be a JSON object`},
		{call("get_revision_diff", strings.Replace(diffArgs, `"a+b"`, `null`, 1)), `argument "cursor" must be a string`},
		{call("get_revision_diff", strings.Replace(diffArgs, hash, "bad", 1)), `argument "content_digest" must be a 64-character lowercase hex digest`},
	}
	var lines []string
	for _, tc := range cases {
		lines = append(lines, tc.args)
	}
	c := &clientStub{}
	got := exchange(t, c, lines...)
	if len(got) != len(cases) || len(c.calls) != 0 {
		t.Fatalf("replies=%d, calls=%+v", len(got), c.calls)
	}
	for i, tc := range cases {
		if got[i].Error == nil || got[i].Error.Code != -32602 || !strings.Contains(got[i].Error.Message, tc.want) {
			t.Fatalf("request %s: want %q, got %+v", tc.args, tc.want, got[i].Error)
		}
	}
}

func TestToolErrors(t *testing.T) {
	de := domain.WrapError(domain.ErrCodeStaleRevision, "digest changed", errors.New("secret cause"))
	de.Details = map[string]any{"current_revision_id": "new"}
	for code, err := range map[string]error{
		"STALE_REVISION": fmt.Errorf("secret wrapper: %w", de),
		"INTERNAL_ERROR": errors.New("secret internal error"),
	} {
		t.Run(code, func(t *testing.T) {
			got := exchange(t, &clientStub{err: err}, call("run_check", checkArgs))
			if len(got) != 1 {
				t.Fatalf("responses: %d", len(got))
			}
			text := got[0].text(t, true)
			var body struct {
				Code, Message string
				Details       map[string]any
			}
			if json.Unmarshal([]byte(text), &body) != nil || body.Code != code || strings.Contains(text, "secret") ||
				(code == "STALE_REVISION" && (body.Message != de.Message || !reflect.DeepEqual(body.Details, de.Details))) {
				t.Fatalf("wrong error: %s", text)
			}
		})
	}
}
