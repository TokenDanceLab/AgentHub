package embedded_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/embedded"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type demoClient struct {
	*embedded.DemoInstance
	client *http.Client
}

func launchDemo(t *testing.T, keep bool) demoClient {
	t.Helper()
	d, err := embedded.StartDemo(t.Context(), embedded.DemoOptions{KeepTemp: keep, WriteRuntimeFile: true})
	if err != nil {
		t.Fatal(err)
	}
	c := demoClient{d, &http.Client{Transport: &http.Transport{}, Timeout: 30 * time.Second}}
	t.Cleanup(func() {
		c.client.CloseIdleConnections()
		if err := d.Shutdown(nil); err != nil {
			t.Error(err)
		}
		if !keep {
			if _, err := os.Stat(filepath.Dir(d.DataDir)); !os.IsNotExist(err) {
				t.Errorf("sandbox survived shutdown: %v", err)
			}
		}
	})
	return c
}

func (c demoClient) api(t *testing.T, path string, in any, status int, out any) {
	t.Helper()
	method := http.MethodGet
	var body bytes.Buffer
	if in != nil {
		method = http.MethodPost
		if err := json.NewEncoder(&body).Encode(in); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), method, c.URL()+"/v2/"+path, &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.BearerToken())
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status {
		t.Fatalf("%s HTTP %d: %s (%v)", path, resp.StatusCode, raw, err)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatal(err)
		}
	}
}

func (c demoClient) wait(t *testing.T, ready func(domain.WorkDetail) bool) domain.WorkDetail {
	t.Helper()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	deadline := time.NewTimer(90 * time.Second)
	defer deadline.Stop()
	for {
		var snap domain.EngineSnapshot
		c.api(t, "snapshot?work_id="+c.WorkID, nil, 200, &snap)
		if len(snap.Harnesses) != 1 || snap.Harnesses[0].ID != "demo" {
			t.Fatal("demo exposed non-scripted harnesses")
		}
		if snap.Selected == nil {
			t.Fatal("missing demo work")
		}
		w := *snap.Selected
		if ready(w) {
			return w
		}
		for _, r := range w.Runs {
			if r.State == domain.RunStateFailed || r.State == domain.RunStateCancelled {
				t.Fatalf("unexpected %s: %v, checks=%+v", r.State, r.ErrorMessage, w.Checks)
			}
		}
		select {
		case <-tick.C:
		case <-deadline.C:
			t.Fatalf("timeout waiting for demo: %+v", w)
		}
	}
}

func (c demoClient) pending(t *testing.T, tier domain.PermissionTier) domain.WorkDetail {
	t.Helper()
	w := c.wait(t, func(w domain.WorkDetail) bool { return len(w.Interactions) == 1 })
	if len(w.Runs) != 1 || w.Runs[0].HarnessID != "demo" || w.Interactions[0].Tier != tier || len(w.Revisions) != 0 {
		t.Fatalf("unexpected approval: %+v", w)
	}
	return w
}

func (c demoClient) decide(t *testing.T, w domain.WorkDetail, state domain.InteractionState, status int) {
	t.Helper()
	i := w.Interactions[0]
	c.api(t, "interactions/"+i.InteractionID+"/decide", domain.DecideInteractionInput{RunID: i.RunID, Decision: state}, status, nil)
}

func TestDemoDelivery(t *testing.T) {
	for _, mode := range []domain.DeliveryMode{domain.DeliveryModeBranch, domain.DeliveryModeLocalApply} {
		t.Run(string(mode), func(t *testing.T) {
			c := launchDemo(t, false)
			w := c.pending(t, domain.PermissionTierT1)
			work := w.Work
			if _, err := os.Stat(filepath.Join(work.WorktreePath, "greet.go")); !os.IsNotExist(err) {
				t.Fatal("write before approval")
			}
			var output domain.RunOutputPage
			c.api(t, "runs/"+w.Runs[0].RunID+"/output", nil, 200, &output)
			for _, kind := range []string{"[thinking]", "[tool_call]", "[tool_result]"} {
				if !strings.Contains(output.Content, kind) {
					t.Fatalf("missing %s in %q", kind, output.Content)
				}
			}
			c.decide(t, w, domain.InteractionStateApprovedForRun, 200)
			w = c.pending(t, domain.PermissionTierT2)
			c.decide(t, w, domain.InteractionStateApprovedForRun, 400)
			if _, err := os.Stat(filepath.Join(work.WorktreePath, "legacy.go")); err != nil {
				t.Fatal(err)
			}
			c.decide(t, w, domain.InteractionStateApprovedOnce, 200)
			w = c.wait(t, func(w domain.WorkDetail) bool { return len(w.Revisions) == 1 })
			rev := w.Revisions[0]
			var diff domain.RevisionDiff
			c.api(t, "revisions/"+rev.RevisionID+"/diff?content_digest="+rev.ContentDigest, nil, 200, &diff)
			if diff.ContentDigest != rev.ContentDigest || len(diff.Files) != 3 {
				t.Fatalf("unexpected diff: %+v", diff)
			}
			c.api(t, "checks", domain.StartCheckInput{WorkID: c.WorkID, RevisionID: rev.RevisionID, ExpectedRevisionDigest: rev.ContentDigest, CheckName: "go-test"}, 202, nil)
			w = c.wait(t, func(w domain.WorkDetail) bool { return w.Revisions[0].State == domain.RevisionStateVerified })
			if len(w.Checks) != 1 || w.Checks[0].Status != domain.CheckStatusPassed || !strings.Contains(w.Checks[0].EvidenceJSON, "example.com/welcome") {
				t.Fatalf("missing go test evidence: %+v", w.Checks)
			}
			var dec domain.Decision
			c.api(t, "decisions", domain.RecordDecisionInput{WorkID: c.WorkID, RevisionID: rev.RevisionID, ExpectedRevisionDigest: rev.ContentDigest, Mode: mode, Verdict: domain.DecisionVerdictAccept}, 201, &dec)
			var del domain.Delivery
			c.api(t, "deliveries", domain.DeliverInput{Op: "deliver", Mode: mode, WorkID: c.WorkID, RevisionID: rev.RevisionID, ExpectedRevisionDigest: rev.ContentDigest, DecisionID: dec.DecisionID, IdempotencyKey: "demo-" + c.WorkID}, 202, &del)
			if del.State != domain.DeliveryStateCommitted {
				t.Fatalf("delivery: %+v", del)
			}
			git := func(args ...string) string {
				t.Helper()
				cmd := exec.CommandContext(t.Context(), "git", args...)
				cmd.Dir = c.RepoPath
				cmd.Env = testGitEnv()
				b, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v %s", args, err, b)
				}
				return strings.TrimSpace(string(b))
			}
			ref := "main"
			if mode == domain.DeliveryModeBranch {
				ref = "agenthub/" + c.WorkID
				if git("rev-parse", "main") != work.BaseCommit {
					t.Fatal("branch delivery moved main")
				}
			} else if git("status", "--porcelain") != "" {
				t.Fatal("local checkout differs from HEAD")
			}
			if git("rev-parse", ref+"^") != work.BaseCommit || git("ls-tree", "--name-only", ref) != ".gitignore\ngo.mod\ngreet.go\ngreet_test.go" {
				t.Fatal("wrong delivered tree or parent")
			}
			for _, name := range []string{"greet.go", "greet_test.go"} {
				b, err := os.ReadFile(filepath.Join(work.WorktreePath, name))
				if err != nil || git("show", ref+":"+name) != strings.TrimSpace(string(b)) {
					t.Fatalf("wrong delivered %s: %v", name, err)
				}
			}
		})
	}
}

func TestDemoRejectAndKeep(t *testing.T) {
	c := launchDemo(t, true)
	defer func() {
		_ = c.Shutdown(nil)
		if err := os.RemoveAll(filepath.Dir(c.DataDir)); err != nil {
			t.Error(err)
		}
	}()
	w := c.pending(t, domain.PermissionTierT1)
	c.decide(t, w, domain.InteractionStateRejected, 200)
	w = c.wait(t, func(w domain.WorkDetail) bool { return w.Runs[0].State == domain.RunStateFailed })
	if len(w.Revisions) != 0 {
		t.Fatal("rejection produced a revision")
	}
	if _, err := os.Stat(filepath.Join(w.Work.WorktreePath, "greet.go")); !os.IsNotExist(err) {
		t.Fatal("rejected write applied")
	}
	if err := c.Shutdown(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(c.DataDir, "runtime.json")); !os.IsNotExist(err) {
		t.Fatal("runtime file retained")
	}
	if _, err := os.Stat(filepath.Join(c.RepoPath, "legacy.go")); err != nil {
		t.Fatal(err)
	}
}

func TestDemoShutdownPending(t *testing.T) {
	c := launchDemo(t, false)
	c.pending(t, domain.PermissionTierT1)
	if err := c.Shutdown(nil); err != nil {
		t.Fatal(err)
	}
}
