package lifecycle

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProcessExecutorHelperRunsFromModeArgument(t *testing.T) {
	cmd := exec.Command(os.Args[0], processExecutorHelperRunFlag, "--", "success")
	cmd.Env = withoutEnvKey(os.Environ(), "AGENTHUB_PROCESS_EXECUTOR_HELPER")
	cmd.Env = append(cmd.Env,
		"AGENTHUB_RUN_ID=run_helper",
		"AGENTHUB_PROJECT_ID=proj_helper",
		"AGENTHUB_THREAD_ID=thread_helper",
	)

	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("helper command returned error: %v\n%s", err, output)
	}
	text := string(output)
	for _, want := range []string{
		"stdout chunk",
		"stderr chunk",
		"run=run_helper",
		"project=proj_helper",
		"thread=thread_helper",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("helper output = %q, want %q", text, want)
		}
	}
}

func withoutEnvKey(env []string, key string) []string {
	filtered := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if strings.EqualFold(name, key) {
			continue
		}
		filtered = append(filtered, kv)
	}
	return filtered
}

func TestProcessExecutorHelper(t *testing.T) {
	mode, ok := processExecutorHelperMode()
	if !ok {
		return
	}
	switch mode {
	case "success":
		fmt.Fprintf(
			os.Stdout,
			"stdout chunk\nrun=%s\nproject=%s\nthread=%s\n",
			os.Getenv("AGENTHUB_RUN_ID"),
			os.Getenv("AGENTHUB_PROJECT_ID"),
			os.Getenv("AGENTHUB_THREAD_ID"),
		)
		fmt.Fprint(os.Stderr, "stderr chunk\n")
	case "fail":
		fmt.Fprint(os.Stderr, "failure chunk\n")
		os.Exit(7)
	case "sleep":
		time.Sleep(5 * time.Second)
	case "stdin-read":
		buf := make([]byte, 1024)
		_, err := os.Stdin.Read(buf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "stdin read error: %v\n", err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stdout, "stdin-ok\n")
	case "pwd":
		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "getwd: %v\n", err)
			os.Exit(3)
		}
		fmt.Fprintf(os.Stdout, "cwd=%s\n", filepath.Clean(cwd))
	case "args":
		fmt.Fprintf(os.Stdout, "args=%s\n", strings.Join(os.Args, "\n"))
	case "env":
		fmt.Fprintf(
			os.Stdout,
			"profileRun=%s\nprofileProject=%s\nprofileThread=%s\n",
			os.Getenv("PROFILE_RUN"),
			os.Getenv("PROFILE_PROJECT"),
			os.Getenv("PROFILE_THREAD"),
		)
	case "inherited-env":
		fmt.Fprintf(os.Stdout, "inherited=%s\n", os.Getenv("AGENTHUB_INHERITED_ENV_FOR_TEST"))
	case "sanitized-env":
		path := os.Getenv("PATH")
		if path == "" {
			fmt.Fprint(os.Stderr, "PATH not inherited (whitelisted var missing)\n")
			os.Exit(1)
		}
		fmt.Fprintf(os.Stdout, "sanitizedPath=%s\n", path)
		randomSecret := os.Getenv("RANDOM_TEST_SECRET_TOKEN")
		if randomSecret != "" {
			fmt.Fprintf(os.Stdout, "randomSecret=%s\n", randomSecret)
		}
		if helper := os.Getenv("AGENTHUB_TEST_EXTRA_ENV"); helper != "" {
			fmt.Fprintf(os.Stdout, "testExtraEnv=%s\n", helper)
		}
		if token := os.Getenv("AGENTHUB_DAEMON_AUTH_TOKEN"); token != "" {
			fmt.Fprintf(os.Stdout, "edgeAuthToken=%s\n", token)
		}
		if secret := os.Getenv("AGENTHUB_JWT_SECRET"); secret != "" {
			fmt.Fprintf(os.Stdout, "jwtSecret=%s\n", secret)
		}
		if password := os.Getenv("AGENTHUB_DB_PASSWORD"); password != "" {
			fmt.Fprintf(os.Stdout, "dbPassword=%s\n", password)
		}
	case "events-json":
		fmt.Fprintln(os.Stdout, `[
            {"type":"run.agent.session_init","payload":{"sessionId":"session_1"}},
            {"type":"run.agent.tool_call","payload":{"callId":"call_read","toolName":"read"}},
            {"type":"run.agent.permission_requested","payload":{"requestId":"perm_shell","toolName":"bash"}},
            {"type":"run.agent.result","payload":{"success":true}}
        ]`)
	case "runner-contract-json":
		fmt.Fprintln(os.Stdout, `[
            {"type":"run.agent.session_init","payload":{"sessionId":"runner_session_1"}},
            {"type":"run.agent.text_block","payload":{"content":"runner transcript fixture"}},
            {"type":"run.agent.task_progress","payload":{"status":"running","percent":50}},
            {"type":"run.agent.route_decision","payload":{"action":"delegate"}},
            {"type":"run.agent.permission_requested","payload":{"requestId":"perm_runner_write","toolName":"write","riskLevel":"high","input":{"path":"fixture.patch"}}},
            {"type":"run.agent.file_change","payload":{"path":"fixture.patch","kind":"modified","diff":"@@ fixture @@"}},
            {"type":"artifact.created","payload":{"artifactId":"artifact_runner_report","path":"runner-report.json","kind":"file","sizeBytes":256}},
            {"type":"run.agent.result","payload":{"success":true}}
        ]`)
	case "malformed-json":
		fmt.Fprintln(os.Stdout, `[not-json`)
	case "error-json":
		fmt.Fprintln(os.Stdout, `[
            {"type":"run.agent.permission_requested","payload":{"requestId":"perm_error","toolName":"bash"}},
            {"type":"run.agent.result","payload":{"success":false,"terminalReason":"error"}}
        ]`)
	default:
		fmt.Fprintf(os.Stderr, "unknown helper mode %q\n", mode)
		os.Exit(2)
	}
	os.Exit(0)
}

func processExecutorHelperMode() (string, bool) {
	if os.Getenv("AGENTHUB_PROCESS_EXECUTOR_HELPER") != "1" && !hasArg(os.Args, processExecutorHelperRunFlag) {
		return "", false
	}
	if len(os.Args) == 0 {
		return "", false
	}
	return os.Args[len(os.Args)-1], true
}

func hasArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}
