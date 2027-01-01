package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

const hash = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"

type clientStub struct {
	calls []any
	snap  domain.EngineSnapshot
	err   error
}

func (c *clientStub) GetSnapshot(_ context.Context, id string) (domain.EngineSnapshot, error) {
	c.calls = append(c.calls, "snapshot:"+id)
	return c.snap, c.err
}

func (c *clientStub) CaptureRevision(_ context.Context, id string) (domain.Revision, error) {
	c.calls = append(c.calls, "stage:"+id)
	return domain.Revision{ThreadID: id, RevisionID: "rev", ContentDigest: hash, State: domain.RevisionStateDraft}, c.err
}

func (c *clientStub) StartCheck(_ context.Context, in domain.StartCheckInput) (domain.Check, error) {
	c.calls = append(c.calls, in)
	return domain.Check{CheckID: "check", RevisionID: in.RevisionID, ContentDigest: in.ExpectedRevisionDigest, Status: domain.CheckStatusRunning}, c.err
}

func (c *clientStub) GetRevisionDiff(_ context.Context, req domain.DiffRequest) (domain.RevisionDiff, error) {
	c.calls = append(c.calls, req)
	return domain.RevisionDiff{
		ThreadID: req.ThreadID, RevisionID: req.RevisionID, ContentDigest: req.ContentDigest,
		Files: []domain.DiffFile{{Path: "file", Patch: "+one\n+two"}}, NextCursor: "next",
	}, c.err
}

func TestNewServer(t *testing.T) {
	if _, err := NewServer(" ", &clientStub{}); err == nil {
		t.Fatal("accepted blank work")
	}
	if _, err := NewServer("work", nil); err == nil {
		t.Fatal("accepted nil client")
	}
	c := &clientStub{}
	s, err := NewServer("  bound  ", c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.invoke(t.Context(), "stage_revision", nil); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.calls, []any{"stage:bound"}) {
		t.Fatalf("thread ID was not trimmed: %v", c.calls)
	}
}

func TestStageRevisionAllowsOmittedArguments(t *testing.T) {
	c := &clientStub{}
	got := exchange(t, c, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"stage_revision"}}`)
	if len(got) != 1 || !reflect.DeepEqual(c.calls, []any{"stage:bound"}) {
		t.Fatalf("unexpected replies or calls: %+v %v", got, c.calls)
	}
	if text := got[0].text(t, false); !strings.Contains(text, `"revision_id":"rev"`) {
		t.Fatalf("unexpected payload: %s", text)
	}
}

type response struct {
	JSONRPC string
	ID      json.RawMessage
	Result  json.RawMessage
	Error   *struct {
		Code    int
		Message string
	}
}

// Exercise both directions of stdio and require every reply to fit one line.
func exchange(t *testing.T, client Client, lines ...string) []response {
	t.Helper()
	s, err := NewServer("bound", client)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	input, send := io.Pipe()
	output, receive := io.Pipe()
	defer input.Close()
	defer output.Close()
	done := make(chan error, 1)
	go func() {
		err := s.Serve(ctx, input, receive)
		_ = receive.CloseWithError(err)
		done <- err
	}()
	sent := make(chan error, 1)
	go func() {
		_, err := io.WriteString(send, strings.Join(lines, "\n")+"\n")
		_ = send.Close()
		sent <- err
	}()
	reader := bufio.NewReader(output)
	var replies []response
	for {
		line, err := reader.ReadBytes('\n')
		if err == io.EOF && len(line) == 0 {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		var reply response
		if json.Unmarshal(line, &reply) != nil || reply.JSONRPC != "2.0" || reply.ID == nil || (reply.Result == nil) == (reply.Error == nil) {
			t.Fatalf("bad JSON-RPC frame %q", line)
		}
		replies = append(replies, reply)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-sent; err != nil || ctx.Err() != nil {
		t.Fatalf("send: %v, context: %v", err, ctx.Err())
	}
	return replies
}

func call(name, args string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args)
}

func (r response) text(t *testing.T, wantError bool) string {
	t.Helper()
	var result struct {
		Content []struct{ Type, Text string }
		IsError bool
	}
	if json.Unmarshal(r.Result, &result) != nil || result.IsError != wantError || len(result.Content) != 1 ||
		result.Content[0].Type != "text" || !json.Valid([]byte(result.Content[0].Text)) {
		t.Fatalf("invalid tool result %+v: %s", r.Error, r.Result)
	}
	return result.Content[0].Text
}

const ping = `{"jsonrpc":"2.0","id":9007199254740993,"method":"ping"}`

func TestHandshakeAndNotifications(t *testing.T) {
	c := &clientStub{}
	for _, version := range []string{"2024-11-05", "2025-03-26"} {
		got := exchange(t, c,
			fmt.Sprintf(`{"jsonrpc":"2.0","id":"init","method":"initialize","params":{"protocolVersion":%q,"capabilities":{}}}`, version),
			`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
			`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"stage_revision"}}`,
			`{"jsonrpc":"2.0","method":"other"}`, ping)
		if len(got) != 2 || string(got[0].ID) != `"init"` || string(got[1].ID) != "9007199254740993" ||
			string(got[1].Result) != "{}" || len(c.calls) != 0 {
			t.Fatalf("unexpected replies or calls: %+v %v", got, c.calls)
		}
		var init struct {
			ProtocolVersion string
			Capabilities    map[string]json.RawMessage
			ServerInfo      struct{ Name, Version string }
			Instructions    string
		}
		if json.Unmarshal(got[0].Result, &init) != nil || init.ProtocolVersion != version || len(init.Capabilities) != 1 ||
			string(init.Capabilities["tools"]) != "{}" || init.ServerInfo.Name != "agenthub-mcp" || init.ServerInfo.Version != "1" ||
			init.Instructions == "" {
			t.Fatalf("initialize: %s", got[0].Result)
		}
	}
}

func TestListTools(t *testing.T) {
	got := exchange(t, &clientStub{}, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	var list struct {
		Tools []struct {
			Name, Description string
			InputSchema       struct {
				Type                 string
				Properties           map[string]struct{ Type, Description string }
				Required             []string
				AdditionalProperties *bool
			}
		}
	}
	want := map[string][]string{
		"stage_revision": nil, "get_thread_status": nil,
		"run_check":         {"revision_id", "expected_revision_digest", "check_name"},
		"get_revision_diff": {"revision_id", "content_digest"},
	}
	if len(got) != 1 || json.Unmarshal(got[0].Result, &list) != nil || len(list.Tools) != len(want) {
		t.Fatalf("unexpected list: %+v", got)
	}
	for _, item := range list.Tools {
		s := item.InputSchema
		required, ok := want[item.Name]
		delete(want, item.Name)
		if !ok || item.Description == "" || s.Type != "object" || s.Properties == nil || s.AdditionalProperties == nil || *s.AdditionalProperties ||
			!reflect.DeepEqual(s.Required, required) {
			t.Fatalf("unexpected tool: %+v", item)
		}
		if item.Name == "get_revision_diff" {
			required = append(required, "cursor")
		}
		if len(s.Properties) != len(required) {
			t.Fatalf("incorrect properties: %+v", item)
		}
		for _, key := range required {
			if s.Properties[key].Type != "string" || s.Properties[key].Description == "" {
				t.Fatalf("missing %s: %+v", key, item)
			}
		}
	}
}

func TestMalformedAndOversizedFrames(t *testing.T) {
	c := &clientStub{}
	got := exchange(t, c, "{", `{"id":1,"method":"ping"}`, `{"jsonrpc":"2.0","id":{},"method":"ping"}`,
		strings.Repeat(" ", 2*maxLine+4)+call("stage_revision", "{}"), ping)
	if len(got) != 5 || string(got[4].Result) != "{}" || len(c.calls) != 0 {
		t.Fatalf("failed to resynchronize: %+v, calls=%v", got, c.calls)
	}
	for i, code := range []int{-32700, -32600, -32600, -32700} {
		if got[i].Error == nil || got[i].Error.Code != code || string(got[i].ID) != "null" {
			t.Fatalf("frame %d: %+v", i, got[i])
		}
	}
}

func TestCancelBlockedIO(t *testing.T) {
	for _, phase := range []string{"read", "write"} {
		t.Run(phase, func(t *testing.T) {
			in, send := io.Pipe()
			out, receive := io.Pipe()
			defer send.Close()
			defer out.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s, err := NewServer("bound", &clientStub{})
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- s.Serve(ctx, in, receive) }()
			if phase == "read" {
				_, err = io.WriteString(send, "{")
			} else {
				if _, err = io.WriteString(send, ping+"\n"); err == nil {
					_, err = out.Read(make([]byte, 1))
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("Serve still blocked")
			}
		})
	}
}

func TestTransportErrors(t *testing.T) {
	s, err := NewServer("bound", &clientStub{})
	if err != nil {
		t.Fatal(err)
	}
	r, w := io.Pipe()
	injected := errors.New("read failed")
	_ = w.CloseWithError(injected)
	if err := s.Serve(t.Context(), r, io.Discard); !errors.Is(err, injected) {
		t.Fatalf("read error: %v", err)
	}
	r, w = io.Pipe()
	_ = r.Close()
	if err := s.Serve(t.Context(), strings.NewReader(ping), w); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("write error: %v", err)
	}
}
