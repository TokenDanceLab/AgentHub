package proc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestSanitizeEnv(t *testing.T) {
	base := []string{"PATH=tools", "HOME=here", "OPENAI_API_KEY=one=two", "ANTHROPIC_API_KEY=other", "HOST_TOKEN=private", "SSH_AUTH_SOCK=sock", "GIT_ASKPASS=prompt", "AGENTHUB_TOKEN=internal", "AWS_SECRET_KEY=cloud", "GCP_SECRET=cloud", "GOOGLE_APPLICATION_CREDENTIALS=creds", "COOKIE=session", "SESSION_ID=session"}
	check, err := SanitizeEnv(base, nil, nil)
	if err != nil || !slices.Equal(check, []string{"HOME=here", "PATH=tools"}) {
		t.Fatalf("check env %q: %v", check, err)
	}
	harness, err := SanitizeEnv(base, []string{"OPENAI_API_KEY"}, map[string]string{"HOME": "override"})
	if err != nil || !slices.Equal(harness, []string{"HOME=override", "OPENAI_API_KEY=one=two", "PATH=tools"}) {
		t.Fatalf("profile env %q: %v", harness, err)
	}
	mixed, err := SanitizeEnv([]string{"OpenAI_API_Key=mixed"}, []string{"OPENAI_API_KEY"}, nil)
	if err != nil || (len(mixed) > 0) != (runtime.GOOS == "windows") {
		t.Fatalf("mixed case %q: %v", mixed, err)
	}
	for _, key := range []string{"", "BAD=KEY", "NUL\x00KEY", "BAD KEY", "AGENTHUB_TOKEN", "SSH_AUTH_SOCK", "GIT_ASKPASS", "AWS_KEY", "GCP_KEY", "GOOGLE_APPLICATION_CREDENTIALS", "COOKIE", "SESSION_ID"} {
		_, err = SanitizeEnv(nil, []string{key}, nil)
		if !domain.HasCode(err, domain.ErrCodeEnvDenied) {
			t.Errorf("allowed auth %q", key)
		}
		_, err = SanitizeEnv(nil, nil, map[string]string{key: "sensitive"})
		if !domain.HasCode(err, domain.ErrCodeEnvDenied) || strings.Contains(err.Error(), "sensitive") {
			t.Errorf("override %q: %v", key, err)
		}
	}
	for _, overrides := range []map[string]string{{"OPENAI_API_KEY": "no"}, {"PATH": "bad\x00value"}} {
		if _, err := SanitizeEnv(nil, nil, overrides); !domain.HasCode(err, domain.ErrCodeEnvDenied) {
			t.Errorf("unexpected override result %v", err)
		}
	}
	for _, item := range []string{"broken", "=value", "NUL\x00KEY=val", "PATH=bad\x00value"} {
		if _, err := SanitizeEnv([]string{item}, nil, nil); !domain.HasCode(err, domain.ErrCodeEnvDenied) {
			t.Errorf("unexpected base result %v", err)
		}
	}
	if runtime.GOOS == "windows" {
		got, err := SanitizeEnv([]string{"=C:=C:\\workspace", "=::=::\\", "PATH=tools"}, nil, nil)
		if err != nil || !slices.Equal(got, []string{"PATH=tools"}) {
			t.Fatalf("windows hidden drive env rejected: got=%q err=%v", got, err)
		}
	}
}

func TestRedactAcrossReads(t *testing.T) {
	secrets := []string{"example-long", "example", "", "other"}
	input := "a example-long example other"
	want := "a [REDACTED] [REDACTED] [REDACTED]"
	if got := Redact(input, secrets); got != want {
		t.Fatal(got)
	}
	for i := 0; i <= len(input); i++ {
		first, rest := redactChunk(input[:i], secrets, false)
		if got := first + Redact(rest+input[i:], secrets); got != want {
			t.Fatalf("split %d: %q", i, got)
		}
	}
}

const helperFlag = "-test.run=^TestProcHelper$"

func TestProcHelper(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "--" {
		return
	}
	switch os.Args[len(os.Args)-1] {
	case "exit":
		if os.Getenv("AGENTHUB_TOKEN") != "" || os.Getenv("OPENAI_API_KEY") != "" {
			os.Exit(8)
		}
		_, _ = io.Copy(os.Stdout, os.Stdin)
		os.Exit(7)
	case "stderr":
		_, _ = fmt.Fprint(os.Stderr, strings.Repeat("x", 1<<20), " diagnostic ", os.Getenv("OPENAI_API_KEY"), " end")
		os.Exit(0)
	case "grace":
		signal.Ignore(syscall.SIGTERM)
		_, _ = fmt.Fprintln(os.Stdout, "ready")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	case "stubborn":
		signal.Ignore(syscall.SIGTERM)
		_, _ = fmt.Fprintln(os.Stdout, "ready")
		<-time.After(20 * time.Second)
		os.Exit(9)
	}
}

func startHelper(t *testing.T, mode string, grace time.Duration) (domain.ProcessSupervisor, domain.ProcStreams) {
	t.Helper()
	spec := domain.ProcSpec{Executable: os.Args[0], Args: []string{helperFlag, "--", mode}, Grace: grace}
	if mode == "stderr" {
		spec.Env = []string{"OPENAI_API_KEY=secret-value"}
	}
	s := NewSupervisor()
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	streams, err := s.Start(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if mode == "grace" || mode == "stubborn" {
		line, err := bufio.NewReader(streams.Stdout).ReadString('\n')
		if err != nil || line != "ready\n" {
			t.Fatalf("readiness %q: %v", line, err)
		}
	}
	return s, streams
}

func TestNormalExitAndScope(t *testing.T) {
	t.Setenv("AGENTHUB_TOKEN", "must-not-inherit")
	t.Setenv("OPENAI_API_KEY", "must-not-inherit")
	s, streams := startHelper(t, "exit", 0)
	if _, err := io.WriteString(streams.Stdin, "echo"); err != nil {
		t.Fatal(err)
	}
	if err := streams.Stdin.Close(); err != nil {
		t.Fatal(err)
	}
	exit, err := s.WaitQuiescent(t.Context())
	if err != nil || exit.Code != 7 || exit.Forced {
		t.Fatalf("exit %+v: %v", exit, err)
	}
	out, err := io.ReadAll(streams.Stdout)
	if err != nil || string(out) != "echo" {
		t.Fatalf("stdout %q: %v", out, err)
	}
	raw := s.(*Supervisor).ScopeJSON()
	var scope processScope
	if json.Unmarshal([]byte(raw), &scope) != nil || scope.PID <= 1 || scope.Platform != runtime.GOOS || scope.PGID != scope.PID || scope.StartedAt <= 0 {
		t.Fatal(raw)
	}
	proof, err := NewInspector().InspectAndDrain(t.Context(), raw)
	if err != nil || !proof.Empty {
		t.Fatalf("dead scope %+v: %v", proof, err)
	}
}

func TestStderrTail(t *testing.T) {
	for _, read := range []bool{false, true} {
		t.Run(fmt.Sprintf("reader=%v", read), func(t *testing.T) {
			s, streams := startHelper(t, "stderr", 0)
			const suffix = " diagnostic [REDACTED] end"
			if read {
				data, err := io.ReadAll(streams.Stderr)
				if err != nil || strings.Contains(string(data), "secret-value") || !strings.HasSuffix(string(data), suffix) {
					t.Fatalf("stream len=%d: %v", len(data), err)
				}
			}
			exit, err := s.WaitQuiescent(t.Context())
			if err != nil || exit.Code != 0 || len(exit.StderrTail) != 16<<10 || !strings.HasSuffix(exit.StderrTail, suffix) || strings.Contains(exit.StderrTail, "secret-value") {
				t.Fatalf("exit %d tail len=%d: %v", exit.Code, len(exit.StderrTail), err)
			}
		})
	}
}

func TestGracefulCancel(t *testing.T) {
	s, _ := startHelper(t, "grace", 0)
	if err := s.Cancel(t.Context()); err != nil {
		t.Fatal(err)
	}
	exit, err := s.WaitQuiescent(t.Context())
	if err != nil || exit.Code != 0 || exit.Forced {
		t.Fatalf("exit %+v: %v", exit, err)
	}
}

func TestWaitTimeoutThenCancelEscalates(t *testing.T) {
	const grace = 80 * time.Millisecond
	s, _ := startHelper(t, "stubborn", grace)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := s.WaitQuiescent(ctx); !domain.HasCode(err, domain.ErrCodeProcessTreeUnconfirmed) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout: %v", err)
	}
	start := time.Now()
	if err := s.Cancel(t.Context()); err != nil {
		t.Fatal(err)
	}
	exit, err := s.WaitQuiescent(t.Context())
	if err != nil || !exit.Forced || exit.Code == 0 || time.Since(start) < grace {
		t.Fatalf("exit %+v: %v", exit, err)
	}
}

func TestFailedStartRollsBackPipes(t *testing.T) {
	spec := domain.ProcSpec{Executable: filepath.Join(t.TempDir(), "absent"), Env: []string{}}
	attempt := func() {
		s := NewSupervisor()
		if _, err := s.Start(t.Context(), spec); err == nil {
			_ = s.Close()
			t.Fatal("unexpected start")
		}
	}
	attempt()
	before := openCount(t)
	for range 50 {
		attempt()
	}
	after := openCount(t)
	t.Logf("50 failed starts: before=%d after=%d", before, after)
	if after > before {
		t.Fatalf("leaked %d handles", after-before)
	}
}

func TestInspectorRejectsMalformedScope(t *testing.T) {
	for _, raw := range []string{"", " null ", "{", "{}", "[]", `{"pid":1}`, `{"platform":"other","pid":2,"pgid":2,"started_at":123}`} {
		proof, err := NewInspector().InspectAndDrain(t.Context(), raw)
		empty := raw == "" || raw == " null "
		if err != nil || proof.Empty != empty || !empty && proof.ReasonCode != domain.ErrCodeProcessTreeUnconfirmed {
			t.Errorf("scope %q: %+v %v", raw, proof, err)
		}
	}
}
