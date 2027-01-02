package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type fakeService struct {
	snapshotErr      error
	events           chan domain.LiveEvent
	subscribed       chan context.Context
	subscribedSince  chan int64
	subscribeErr     error
	resolve          func(rel string) (string, string, int64, error)
	approved         *domain.ApproveCommandInput
	decided          *domain.DecideInteractionInput
	threadDetail     *domain.ThreadDetail
	threadDetailErr  error
	skills           []domain.SkillSummary
	skillsErr        error
	export           *domain.ThreadExport
	exportErr        error
	envPatch         *domain.EnvironmentSettingsPatch
	projectInput     *domain.UpdateProjectInput
	transcript       *domain.ThreadTranscript
	transcriptErr    error
	transcriptID     string
	transcriptBefore int
	transcriptLimit  int
	searchResult     *domain.HistorySearchResult
	searchErr        error
	searchQuery      string
	searchProjectID  string
	searchLimit      int
	startRunInput    *domain.StartRunInput
	enqueueInput     *domain.EnqueueTurnInput
	forkInput        *domain.ForkThreadInput
	forkErr          error
	mergeBackInput   *domain.MergeBackInput
	mergeBackErr     error
	mergeBackResult  *domain.MergeBackResult
	updateQueueInput *domain.UpdateQueuedTurnInput
	delegateInput    *domain.DelegateTaskInput
	delegateResult   *domain.DelegateTaskResult
	delegateErr      error
	children         []domain.DelegationSummary
	childrenErr      error
	childrenParent   string
	rollupInput      *domain.RollupDelegationsInput
	rollupResult     *domain.RollupDelegationsResult
	rollupErr        error
	sendInput        *domain.SendToThreadInput
	sendResult       *domain.SendToThreadResult
	sendErr          error
	cancelTreeID     string
	cancelTreeCount  int
	cancelTreeErr    error
}

func (f *fakeService) GetThreadTranscript(_ context.Context, id string, beforeAttempt, limit int) (domain.ThreadTranscript, error) {
	f.transcriptID, f.transcriptBefore, f.transcriptLimit = id, beforeAttempt, limit
	if f.transcriptErr != nil {
		return domain.ThreadTranscript{}, f.transcriptErr
	}
	if f.transcript != nil {
		return *f.transcript, nil
	}
	return domain.ThreadTranscript{ThreadID: id, Turns: []domain.TranscriptTurn{}}, nil
}

func (f *fakeService) SearchHistory(_ context.Context, query, projectID string, limit int) (domain.HistorySearchResult, error) {
	f.searchQuery, f.searchProjectID, f.searchLimit = query, projectID, limit
	if f.searchErr != nil {
		return domain.HistorySearchResult{}, f.searchErr
	}
	if f.searchResult != nil {
		return *f.searchResult, nil
	}
	return domain.HistorySearchResult{Query: query, Matches: []domain.HistorySearchMatch{}}, nil
}

func (f *fakeService) GetThreadDetail(_ context.Context, id string) (domain.ThreadDetail, error) {
	if f.threadDetailErr != nil {
		return domain.ThreadDetail{}, f.threadDetailErr
	}
	if f.threadDetail != nil {
		return *f.threadDetail, nil
	}
	return domain.ThreadDetail{Thread: domain.Thread{ThreadID: id}}, nil
}

func (f *fakeService) ListSkills(_ context.Context, _ string) ([]domain.SkillSummary, error) {
	return f.skills, f.skillsErr
}

func (f *fakeService) ExportThread(_ context.Context, threadID, format string) (domain.ThreadExport, error) {
	if f.exportErr != nil {
		return domain.ThreadExport{}, f.exportErr
	}
	if f.export != nil {
		return *f.export, nil
	}
	return domain.ThreadExport{Format: format, ContentType: "text/markdown; charset=utf-8", Filename: "agenthub-thread.md", Body: []byte("# " + threadID + "\n")}, nil
}

func (*fakeService) GetHealth(_ context.Context) (domain.HealthStatus, error) {
	return domain.HealthStatus{OK: true, EnvironmentID: "env-1", Epoch: 1, Seq: 7}, nil
}

func (f *fakeService) GetSnapshot(_ context.Context, id string) (domain.EngineSnapshot, error) {
	return domain.EngineSnapshot{Seq: 7, Threads: []domain.Thread{{ThreadID: id}}}, f.snapshotErr
}

func (f *fakeService) UpdateEnvironmentSettings(_ context.Context, in domain.EnvironmentSettingsPatch) (domain.EnvironmentMeta, error) {
	if f.envPatch != nil {
		*f.envPatch = in
	}
	var settings domain.EnvironmentSettings
	if in.DefaultEnvMode != nil {
		settings.DefaultEnvMode = *in.DefaultEnvMode
	}
	if in.WorktreeRoot != nil {
		settings.WorktreeRoot = *in.WorktreeRoot
	}
	if in.BranchPrefix != nil {
		settings.BranchPrefix = *in.BranchPrefix
	}
	if in.DefaultRuntimeMode != nil {
		settings.DefaultRuntimeMode = *in.DefaultRuntimeMode
	}
	if in.EnabledHarnesses != nil {
		settings.EnabledHarnesses = *in.EnabledHarnesses
	}
	if in.CustomHarnesses != nil {
		settings.CustomHarnesses = *in.CustomHarnesses
	}
	if in.MCPServers != nil {
		settings.MCPServers = *in.MCPServers
	}
	if in.DisabledSkills != nil {
		settings.DisabledSkills = *in.DisabledSkills
	}
	return domain.EnvironmentMeta{EnvironmentID: "local", Settings: settings}, nil
}

func (*fakeService) RegisterProject(_ context.Context, in domain.RegisterProjectInput) (domain.Project, error) {
	return domain.Project{WorkspaceRoot: in.WorkspaceRoot, Name: in.Name}, nil
}

func (f *fakeService) UpdateProject(_ context.Context, in domain.UpdateProjectInput) (domain.Project, error) {
	if f.projectInput != nil {
		*f.projectInput = in
	}
	var p domain.Project = domain.Project{ProjectID: in.ProjectID}
	if in.Name != nil {
		p.Name = *in.Name
	}
	return p, nil
}

func (*fakeService) DeleteProject(_ context.Context, _ string) error { return nil }

func (*fakeService) InitProjectGit(_ context.Context, id string) (domain.Project, error) {
	return domain.Project{ProjectID: id, Vcs: domain.ProjectVcs{Kind: domain.VcsKindGit}}, nil
}

func (f *fakeService) ApproveProjectCommand(_ context.Context, in domain.ApproveCommandInput) (domain.Project, error) {
	if f.approved != nil {
		*f.approved = in
	}
	return domain.Project{ProjectID: in.ProjectID}, nil
}

func (*fakeService) CreateThread(_ context.Context, in domain.CreateThreadInput) (domain.Thread, *domain.Run, error) {
	thread := domain.Thread{ProjectID: in.ProjectID, Title: in.Title, Goal: in.Goal}
	if !in.StartRun {
		return thread, nil, nil
	}
	return thread, &domain.Run{HarnessID: in.HarnessID}, nil
}

func (*fakeService) UpdateThread(_ context.Context, in domain.UpdateThreadInput) (domain.Thread, error) {
	t := domain.Thread{ThreadID: in.ThreadID}
	if in.Title != nil {
		t.Title = *in.Title
	}
	return t, nil
}

func (*fakeService) DeleteThread(_ context.Context, _ string, _ bool) error { return nil }

func (f *fakeService) ForkThread(_ context.Context, in domain.ForkThreadInput) (domain.Thread, error) {
	if f.forkInput != nil {
		*f.forkInput = in
	}
	if f.forkErr != nil {
		return domain.Thread{}, f.forkErr
	}
	return domain.Thread{
		ThreadID: "forked-thread", ProjectID: "p1", Title: in.Title,
		ParentThreadID: in.SourceThreadID, OriginKind: "fork", ForkAfterRunID: in.AfterRunID,
	}, nil
}

func (f *fakeService) MergeBackContext(_ context.Context, in domain.MergeBackInput) (domain.MergeBackResult, error) {
	if f.mergeBackInput != nil {
		*f.mergeBackInput = in
	}
	if f.mergeBackErr != nil {
		return domain.MergeBackResult{}, f.mergeBackErr
	}
	if f.mergeBackResult != nil {
		return *f.mergeBackResult, nil
	}
	return domain.MergeBackResult{
		TargetThreadID: "parent-thread",
		ContextRef:     domain.ContextRef{Kind: "thread", ThreadID: in.SourceThreadID, Title: "Source", Excerpt: "summary"},
	}, nil
}

func (f *fakeService) DelegateTask(_ context.Context, in domain.DelegateTaskInput) (domain.DelegateTaskResult, error) {
	if f.delegateInput != nil {
		*f.delegateInput = in
	}
	if strings.TrimSpace(in.Task) == "" {
		return domain.DelegateTaskResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "task is required")
	}
	if f.delegateErr != nil {
		return domain.DelegateTaskResult{}, f.delegateErr
	}
	if f.delegateResult != nil {
		return *f.delegateResult, nil
	}
	return domain.DelegateTaskResult{
		Thread: domain.Thread{
			ThreadID: "child-thread", ProjectID: "p1", Title: in.Title,
			ParentThreadID: in.ParentThreadID, OriginKind: domain.OriginKindDelegate,
			ForkAfterRunID: in.ParentRunID, EnvMode: domain.EnvModeLocal, RuntimeMode: in.RuntimeMode,
		},
		Run: domain.Run{RunID: "r-delegate", ThreadID: "child-thread", HarnessID: in.HarnessID, Instruction: in.Task, State: domain.RunStateRunning},
	}, nil
}

func (f *fakeService) ListChildDelegations(_ context.Context, parentThreadID string) ([]domain.DelegationSummary, error) {
	f.childrenParent = parentThreadID
	if f.childrenErr != nil {
		return nil, f.childrenErr
	}
	return f.children, nil
}

func (*fakeService) GetDelegationStatus(_ context.Context, childThreadID string) (domain.DelegationSummary, error) {
	return domain.DelegationSummary{Thread: domain.Thread{ThreadID: childThreadID}, WorkState: domain.WorkStateIdle}, nil
}

func (f *fakeService) RollupChildDelegations(_ context.Context, in domain.RollupDelegationsInput) (domain.RollupDelegationsResult, error) {
	if f.rollupInput != nil {
		*f.rollupInput = in
	}
	if f.rollupErr != nil {
		return domain.RollupDelegationsResult{}, f.rollupErr
	}
	if f.rollupResult != nil {
		return *f.rollupResult, nil
	}
	return domain.RollupDelegationsResult{
		ParentThreadID: in.ParentThreadID,
		Summary:        "rollup",
		ContextRefs:    []domain.ContextRef{},
	}, nil
}

func (f *fakeService) SendToThread(_ context.Context, in domain.SendToThreadInput) (domain.SendToThreadResult, error) {
	if f.sendInput != nil {
		*f.sendInput = in
	}
	if strings.TrimSpace(in.Instruction) == "" {
		return domain.SendToThreadResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "instruction is required")
	}
	if f.sendErr != nil {
		return domain.SendToThreadResult{}, f.sendErr
	}
	if f.sendResult != nil {
		return *f.sendResult, nil
	}
	return domain.SendToThreadResult{
		Delivery: domain.DeliveryStarted,
		Run:      &domain.Run{RunID: "r-send", ThreadID: in.ThreadID, HarnessID: in.HarnessID, Instruction: in.Instruction, State: domain.RunStateRunning},
	}, nil
}

func (f *fakeService) CancelThreadTree(_ context.Context, threadID string) (int, error) {
	f.cancelTreeID = threadID
	if f.cancelTreeErr != nil {
		return 0, f.cancelTreeErr
	}
	return f.cancelTreeCount, nil
}

func (*fakeService) GetLiveDiff(_ context.Context, threadID, repoRelPath, cursor string) (domain.LiveDiffResult, error) {
	return domain.LiveDiffResult{ThreadID: threadID, RepoRelPath: repoRelPath, NextCursor: cursor, Files: []domain.DiffFile{}}, nil
}

func (*fakeService) ListFiles(_ context.Context, _, _, _ string, _ int) (domain.WorkspaceFilesResult, error) {
	return domain.WorkspaceFilesResult{Files: []string{"README.md"}}, nil
}

func (*fakeService) ReadFilePreview(_ context.Context, _, _, relPath string) (domain.WorkspaceFilePreview, error) {
	return domain.WorkspaceFilePreview{Path: relPath, Kind: domain.FilePreviewText, MimeType: "text/plain; charset=utf-8", Text: "ok"}, nil
}

func (f *fakeService) ResolveWorkspaceFile(_ context.Context, _, _, rel string) (string, string, int64, error) {
	if f.resolve != nil {
		return f.resolve(rel)
	}
	return "", "", 0, domain.NewError(domain.ErrCodeNotFound, "not found")
}

func (*fakeService) SaveAttachment(_ context.Context, _, _, filename string, data []byte) (domain.WorkspaceAttachment, error) {
	return domain.WorkspaceAttachment{Path: "/attachments/" + filename, StorageName: filename, Name: filename, MimeType: "application/octet-stream", Size: int64(len(data))}, nil
}

func (*fakeService) OpenAttachment(_ context.Context, _, _, _ string) (string, string, int64, error) {
	return "", "", 0, domain.NewError(domain.ErrCodeNotFound, "not found")
}

func (f *fakeService) StartRun(_ context.Context, in domain.StartRunInput) (domain.Run, error) {
	if f.startRunInput != nil {
		*f.startRunInput = in
	}
	return domain.Run{ThreadID: in.ThreadID, HarnessID: in.HarnessID, Instruction: in.Instruction}, nil
}

func (f *fakeService) EnqueueTurn(_ context.Context, in domain.EnqueueTurnInput) (domain.QueuedTurn, error) {
	if f.enqueueInput != nil {
		*f.enqueueInput = in
	}
	return domain.QueuedTurn{QueueID: "q1", ThreadID: in.ThreadID, HarnessID: in.HarnessID, Instruction: in.Instruction, ContextRefs: in.ContextRefs}, nil
}

func (f *fakeService) UpdateQueuedTurn(_ context.Context, in domain.UpdateQueuedTurnInput) (domain.QueuedTurn, error) {
	if f.updateQueueInput != nil {
		*f.updateQueueInput = in
	}
	inst := ""
	if in.Instruction != nil {
		inst = *in.Instruction
	}
	var refs []domain.ContextRef
	if in.ContextRefs != nil {
		refs = append([]domain.ContextRef(nil), (*in.ContextRefs)...)
	}
	return domain.QueuedTurn{QueueID: in.QueueID, ThreadID: in.ThreadID, Instruction: inst, ContextRefs: refs}, nil
}

func (*fakeService) DeleteQueuedTurn(_ context.Context, _, _ string) error { return nil }

func (*fakeService) CancelRun(_ context.Context, id string) error {
	if id != "r" {
		return domain.NewError(domain.ErrCodeNotFound, "unknown run")
	}
	return nil
}

func (*fakeService) GetRunOutput(_ context.Context, id, cursor string) (domain.RunOutputPage, error) {
	return domain.RunOutputPage{RunID: id, Content: cursor}, nil
}

func (*fakeService) CaptureRevision(_ context.Context, id string) (domain.Revision, error) {
	return domain.Revision{ThreadID: id, Source: domain.RevisionSourceSubmit}, nil
}

func (*fakeService) SyncBase(_ context.Context, id string) (domain.Revision, error) {
	return domain.Revision{ThreadID: id, Source: domain.RevisionSourceSyncBase}, nil
}

func (*fakeService) GetRevisionDiff(_ context.Context, req domain.DiffRequest) (domain.RevisionDiff, error) {
	return domain.RevisionDiff{ThreadID: req.ThreadID, RevisionID: req.RevisionID, ContentDigest: req.ContentDigest, NextCursor: req.Cursor}, nil
}

func (f *fakeService) DecideInteraction(_ context.Context, in domain.DecideInteractionInput) error {
	if f.decided != nil {
		*f.decided = in
	}
	if in.InteractionID != "i" || in.RunID != "r" || in.Decision != domain.InteractionStateApprovedOnce {
		return domain.NewError(domain.ErrCodeInteractionClosed, "interaction closed")
	}
	return nil
}

func (*fakeService) StartCheck(_ context.Context, in domain.StartCheckInput) (domain.Check, error) {
	return domain.Check{RevisionID: in.RevisionID, ContentDigest: in.ExpectedRevisionDigest, CheckName: in.CheckName}, nil
}

func (*fakeService) RecordDecision(_ context.Context, in domain.RecordDecisionInput) (domain.Decision, error) {
	return domain.Decision{Verdict: in.Verdict, TargetDigest: in.TargetDigest, ContentDigest: in.ExpectedRevisionDigest}, nil
}

func (*fakeService) Deliver(_ context.Context, in domain.DeliverInput) (domain.Delivery, error) {
	return domain.Delivery{DeliveryID: in.DeliveryID, ThreadID: in.ThreadID, Mode: in.Mode, IdempotencyKey: in.IdempotencyKey}, nil
}

func (*fakeService) ListHarnesses(context.Context) ([]domain.HarnessProfile, error) {
	return []domain.HarnessProfile{{ID: "h"}}, nil
}

func (*fakeService) ProbeHarness(_ context.Context, id string) (domain.ProbeResult, error) {
	return domain.ProbeResult{HarnessID: id, Available: true}, nil
}

func (*fakeService) InstallHarness(_ context.Context, id string) (domain.HarnessInstallResult, error) {
	return domain.HarnessInstallResult{Available: true, Installed: true, Version: "v0.1.0", Path: id}, nil
}

func (f *fakeService) SubscribeEvents(ctx context.Context) (<-chan domain.LiveEvent, error) {
	return f.SubscribeEventsSince(ctx, 0)
}

func (f *fakeService) SubscribeEventsSince(ctx context.Context, since int64) (<-chan domain.LiveEvent, error) {
	if f.subscribeErr != nil {
		return nil, f.subscribeErr
	}
	if f.subscribedSince != nil {
		f.subscribedSince <- since
	}
	if f.subscribed != nil {
		f.subscribed <- ctx
	}
	return f.events, nil
}

type loopback struct {
	*Server
	url    string
	client *http.Client
}

func start(t *testing.T, svc *fakeService, opts Options) *loopback {
	t.Helper()
	s, err := New(svc, opts)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Serve() }()
	client := &http.Client{
		Transport:     &http.Transport{},
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	t.Cleanup(func() {
		client.CloseIdleConnections()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := s.Shutdown(ctx); err != nil {
			t.Error(err)
		}
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return &loopback{s, "http://" + s.Addr(), client}
}

func (l *loopback) request(t *testing.T, method, path, body string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, l.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if method == "POST" || method == "PATCH" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func (l *loopback) cli(t *testing.T, method, path, body string) *http.Request {
	t.Helper()
	req := l.request(t, method, path, body)
	req.Header.Set("Authorization", "Bearer "+l.BearerToken())
	return req
}

func (l *loopback) do(t *testing.T, req *http.Request, status int, code string) (*http.Response, string) {
	t.Helper()
	resp, err := l.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != status {
		t.Fatalf("%s %s: got %d %s, want %d", req.Method, req.URL.Path, resp.StatusCode, body, status)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("unexpected response headers on %s", req.URL.Path)
	}
	if code != "" {
		var p problem
		if err := json.Unmarshal(body, &p); err != nil || string(p.Code) != code || p.Message == "" {
			t.Fatalf("want %s, got %s", code, body)
		}
	}
	return resp, string(body)
}

func TestLoopbackOnly(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:0", ":0", "[::1]:0", "127.0.0.2:0", "localhost:0", "192.0.2.1:0", "127.0.0.1:65536"} {
		if s, err := New(&fakeService{}, Options{Addr: addr}); err == nil {
			_ = s.Shutdown(t.Context())
			t.Fatalf("accepted %s", addr)
		}
	}
	l := start(t, &fakeService{}, Options{StaticHandler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "mounted")
	})})
	res, body := l.do(t, l.request(t, "GET", "/app", ""), 200, "")
	if body != "mounted" || res.Header.Get("Content-Security-Policy") != "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self'; frame-src 'self' blob:; frame-ancestors 'none'" || res.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("missing static handler or browser protection")
	}
	l.do(t, l.request(t, "GET", "/api/v1/unknown", ""), 401, "UNAUTHORIZED")
	l.do(t, l.cli(t, "GET", "/api/v1/unknown", ""), 404, "NOT_FOUND")
}

func TestAllowedOriginsCORS(t *testing.T) {
	l := start(t, &fakeService{}, Options{
		AllowedOrigins: []string{"http://mygo.localhost", "mygo://localhost"},
	})
	send := func(req *http.Request, wantStatus int) *http.Response {
		t.Helper()
		resp, err := l.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != wantStatus {
			t.Fatalf("%s %s: status=%d want %d", req.Method, req.URL.Path, resp.StatusCode, wantStatus)
		}
		return resp
	}
	// Preflight from allowed desktop origin succeeds with CORS headers.
	opt := l.request(t, "OPTIONS", "/api/v1/snapshot", "")
	opt.Header.Set("Origin", "http://mygo.localhost")
	res := send(opt, 204)
	if res.Header.Get("Access-Control-Allow-Origin") != "http://mygo.localhost" {
		t.Fatalf("missing ACAO header: %q", res.Header.Get("Access-Control-Allow-Origin"))
	}
	// Bearer API call from allowed desktop origin succeeds.
	req := l.cli(t, "GET", "/api/v1/snapshot", "")
	req.Header.Set("Origin", "http://mygo.localhost")
	res = send(req, 200)
	if res.Header.Get("Access-Control-Allow-Origin") != "http://mygo.localhost" {
		t.Fatalf("missing ACAO on GET: %q", res.Header.Get("Access-Control-Allow-Origin"))
	}
	// Desktop IPC must present a Bearer, even with a valid browser cookie.
	session, err := l.signedSession(t.Context(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cookieReq := l.request(t, "GET", "/api/v1/snapshot", "")
	cookieReq.Header.Set("Origin", "http://mygo.localhost")
	cookieReq.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
	send(cookieReq, 401)
	// Unknown cross-origin is still rejected with no ACAO header.
	bad := l.cli(t, "GET", "/api/v1/snapshot", "")
	bad.Header.Set("Origin", "https://evil.example")
	l.do(t, bad, 403, "ORIGIN_DENIED")
	// Cross-origin /api/v1/pair remains forbidden even for allowed desktop origins.
	pairReq := l.request(t, "POST", "/api/v1/pair", `{"code":"abc"}`)
	pairReq.Header.Set("Origin", "http://mygo.localhost")
	send(pairReq, 403)
}

func checkCookie(t *testing.T, resp *http.Response) {
	t.Helper()
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatal("expected one cookie")
	}
	c := cookies[0]
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil || len(raw) != 32 || c.Name != "ah_session" || c.Domain != "" || c.Path != "/" || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Secure {
		t.Fatal("invalid loopback cookie")
	}
}

func TestCallbackRefreshAndRestart(t *testing.T) {
	l := start(t, &fakeService{}, Options{})
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	l.client.Jar = jar
	before := time.Now()
	code, exp := l.IssuePairCode()
	raw, err := base64.RawURLEncoding.DecodeString(code)
	if err != nil || len(raw) != 16 || exp.Before(before.Add(time.Minute)) || exp.After(time.Now().Add(time.Minute)) {
		t.Fatal("invalid pairing token or lifetime")
	}
	path := "/auth/callback?code=" + code
	spoof := l.request(t, "GET", path, "")
	spoof.Host = "example.com"
	l.do(t, spoof, 403, "HOST_DENIED")
	l.do(t, l.request(t, "HEAD", path, ""), 401, "")
	resp, _ := l.do(t, l.request(t, "GET", path, ""), 302, "")
	checkCookie(t, resp)
	if resp.Header.Get("Location") != "/" || resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("unclean callback redirect")
	}
	l.do(t, l.request(t, "GET", path, ""), 401, "UNAUTHORIZED")
	for range 3 {
		_, html := l.do(t, l.request(t, "GET", "/", ""), 200, "")
		if !strings.Contains(html, "AgentHub") {
			t.Fatal("missing placeholder")
		}
		l.do(t, l.request(t, "GET", "/api/v1/snapshot", ""), 200, "")
	}
	next := start(t, &fakeService{}, Options{})
	next.client.Jar = jar
	req := next.request(t, "GET", "/api/v1/snapshot", "")
	if len(jar.Cookies(req.URL)) != 1 {
		t.Fatal("missing previous cookie")
	}
	next.do(t, req, 401, "UNAUTHORIZED")
	req = next.request(t, "GET", "/api/v1/snapshot", "")
	req.Header.Set("Authorization", "Bearer "+l.BearerToken())
	next.do(t, req, 401, "UNAUTHORIZED")
}

func TestManualPairAndGuards(t *testing.T) {
	l := start(t, &fakeService{}, Options{})
	code, _ := l.IssuePairCode()
	body := fmt.Sprintf(`{"code":%q}`, code)
	req := l.request(t, "POST", "/api/v1/pair", body)
	l.do(t, req, 403, "ORIGIN_DENIED")
	req = l.request(t, "POST", "/api/v1/pair", body)
	req.Header.Set("Origin", l.url)
	resp, got := l.do(t, req, 200, "")
	checkCookie(t, resp)
	if strings.TrimSpace(got) != `{"ok":true}` {
		t.Fatal(got)
	}
	l.do(t, l.request(t, "GET", "/auth/callback?code="+code, ""), 401, "UNAUTHORIZED")
	cookie := resp.Cookies()[0]
	token, err := base64.RawURLEncoding.DecodeString(l.BearerToken())
	if len(token) != 32 || err != nil || cookie.Value == l.BearerToken() {
		t.Fatal("invalid bearer")
	}
	l.do(t, l.request(t, "GET", "/api/v1/snapshot", ""), 401, "UNAUTHORIZED")
	req = l.cli(t, "GET", "/api/v1/snapshot", "")
	req.Host = "127.0.0.1:1"
	l.do(t, req, 403, "HOST_DENIED")
	for _, origin := range []string{"null", "https://example.com", l.url + "/", "", "http://localhost:8080"} {
		req = l.cli(t, "GET", "/api/v1/snapshot", "")
		req.Header.Set("Origin", origin)
		l.do(t, req, 403, "ORIGIN_DENIED")
	}
	req = l.cli(t, "POST", "/api/v1/projects", "{}")
	req.Header.Add("Origin", l.url)
	req.Header.Add("Origin", "null")
	l.do(t, req, 403, "ORIGIN_DENIED")
	for _, tc := range []struct {
		origin, csrf string
		status       int
		code         string
	}{
		{"", "1", 403, "CSRF_REQUIRED"}, {l.url, "", 403, "CSRF_REQUIRED"}, {l.url, "0", 403, "CSRF_REQUIRED"},
		{"null", "1", 403, "ORIGIN_DENIED"}, {l.url, "1", 201, ""},
	} {
		req = l.request(t, "POST", "/api/v1/projects", `{"workspace_root":"repo"}`)
		req.AddCookie(cookie)
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		if tc.csrf != "" {
			req.Header.Set("X-AgentHub-CSRF", tc.csrf)
		}
		l.do(t, req, tc.status, tc.code)
	}
	req = l.request(t, "GET", "/api/v1/snapshot", "")
	req.Header.Set("Authorization", "Bearer "+cookie.Value)
	l.do(t, req, 401, "UNAUTHORIZED")
	req = l.cli(t, "POST", "/api/v1/projects", "{}")
	req.Header.Set("Origin", l.url)
	l.do(t, req, 201, "")
}

func TestConcurrentSingleUseAndExpiry(t *testing.T) {
	l := start(t, &fakeService{}, Options{})
	code, _ := l.IssuePairCode()
	const attempts = 12
	results := make(chan int, attempts)
	ready := make(chan struct{})
	for i := range attempts {
		req := l.request(t, "GET", "/auth/callback?code="+code, "")
		if i%2 == 0 {
			req = l.request(t, "POST", "/api/v1/pair", fmt.Sprintf(`{"code":%q}`, code))
			req.Header.Set("Origin", l.url)
		}
		go func() {
			<-ready
			resp, err := l.client.Do(req)
			if err != nil {
				results <- 0
				return
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			results <- resp.StatusCode
		}()
	}
	close(ready)
	success := 0
	for range attempts {
		switch status := <-results; status {
		case 200, 302:
			success++
		case 401:
		default:
			t.Fatalf("unexpected status %d", status)
		}
	}
	if success != 1 {
		t.Fatalf("redeemed %d times", success)
	}
	for range 31 {
		if code, _ = l.IssuePairCode(); code == "" {
			t.Fatal("early rate limit")
		}
	}
	if other, expiry := l.IssuePairCode(); other != "" || !expiry.IsZero() {
		t.Fatal("issuance not rate limited")
	}
	// Expire the outstanding codes without a minute-long wall-clock wait.
	l.pairs.mu.Lock()
	for i := range l.pairs.issued {
		l.pairs.issued[i].expires = time.Now().Add(-time.Second)
	}
	l.pairs.mu.Unlock()
	l.do(t, l.request(t, "GET", "/auth/callback?code="+code, ""), 401, "UNAUTHORIZED")
	if code, _ = l.IssuePairCode(); code == "" {
		t.Fatal("expired codes counted against limit")
	}
}

func TestRequestBounds(t *testing.T) {
	l := start(t, &fakeService{}, Options{})
	for _, body := range []string{"", "null", "[]", `{"extra":true}`, "{}{}", "{}garbage", "{", " {} \n 0", `{"workspace_root":3}`} {
		l.do(t, l.cli(t, "POST", "/api/v1/projects", body), 400, "INVALID_REQUEST")
	}
	for path, body := range map[string]string{
		"/api/v1/runs/r/cancel":         `{"extra":1}`,
		"/api/v1/threads/w/runs":        `{"thread_id":"other"}`,
		"/api/v1/interactions/i/decide": `{"interaction_id":"other"}`,
		"/api/v1/deliveries":            `{"op":"unknown"}`,
	} {
		l.do(t, l.cli(t, "POST", path, body), 400, "INVALID_REQUEST")
	}
	full := "{}" + strings.Repeat(" ", (1<<20)-2)
	l.do(t, l.cli(t, "POST", "/api/v1/projects", full), 201, "")
	l.do(t, l.cli(t, "POST", "/api/v1/projects", full+" "), 413, "REQUEST_TOO_LARGE")
	req := l.cli(t, "POST", "/api/v1/runs/r/cancel", "!"+full)
	req.ContentLength = -1
	l.do(t, req, 413, "REQUEST_TOO_LARGE")
	req = l.cli(t, "GET", "/api/v1/snapshot", full+" ")
	req.ContentLength = -1
	l.do(t, req, 413, "REQUEST_TOO_LARGE")
}

func TestBearerREST(t *testing.T) {
	l := start(t, &fakeService{}, Options{})
	for _, tc := range []struct {
		method, path, body string
		status             int
		want               any
	}{
		{"GET", "/api/v1/snapshot?thread_id=w", "", 200, domain.EngineSnapshot{Seq: 7, Threads: []domain.Thread{{ThreadID: "w"}}}},
		{"PATCH", "/api/v1/environment/settings", `{"default_env_mode":"worktree","branch_prefix":"ah/"}`, 200, domain.EnvironmentMeta{EnvironmentID: "local", Settings: domain.EnvironmentSettings{DefaultEnvMode: domain.EnvModeWorktree, BranchPrefix: "ah/"}}},
		{"GET", "/api/v1/threads/w/diff?repo=api", "", 200, domain.LiveDiffResult{ThreadID: "w", RepoRelPath: "api", Files: []domain.DiffFile{}}},
		{"GET", "/api/v1/revisions/v/diff?thread_id=w&content_digest=d&cursor=a%2Bb", "", 200, domain.RevisionDiff{RevisionID: "v", ThreadID: "w", ContentDigest: "d", NextCursor: "a+b"}},
		{"GET", "/api/v1/runs/r/output?cursor=2", "", 200, domain.RunOutputPage{RunID: "r", Content: "2"}},
		{"GET", "/api/v1/harnesses", "", 200, map[string]any{"harnesses": []domain.HarnessProfile{{ID: "h"}}}},
		{"POST", "/api/v1/harnesses/h/probe", "", 200, domain.ProbeResult{HarnessID: "h", Available: true}},
		{"POST", "/api/v1/projects", `{"workspace_root":"repo","name":"demo"}`, 201, domain.Project{WorkspaceRoot: "repo", Name: "demo"}},
		{"PATCH", "/api/v1/projects/p1", `{"name":"renamed"}`, 200, domain.Project{ProjectID: "p1", Name: "renamed"}},
		{"POST", "/api/v1/projects/p1/git-init", "", 200, domain.Project{ProjectID: "p1", Vcs: domain.ProjectVcs{Kind: domain.VcsKindGit}}},
		{"POST", "/api/v1/projects/p1/approve-command", `{"command_text":"go test ./..."}`, 200, domain.Project{ProjectID: "p1"}},
		{"DELETE", "/api/v1/projects/p1", "", 200, map[string]bool{"ok": true}},
		{"POST", "/api/v1/threads", `{"project_id":"repo","title":"title","goal":"goal","start_run":true,"harness_id":"h"}`, 201, map[string]any{"thread": domain.Thread{ProjectID: "repo", Title: "title", Goal: "goal"}, "run": domain.Run{HarnessID: "h"}}},
		{"POST", "/api/v1/threads", `{"project_id":"repo"}`, 201, map[string]any{"thread": domain.Thread{ProjectID: "repo"}, "run": nil}},
		{"PATCH", "/api/v1/threads/w", `{"title":"updated"}`, 200, domain.Thread{ThreadID: "w", Title: "updated"}},
		{"DELETE", "/api/v1/threads/w", "", 200, map[string]bool{"ok": true}},
		{"POST", "/api/v1/threads/w/runs", `{"instruction":"fix","harness_id":"h"}`, 202, domain.Run{ThreadID: "w", Instruction: "fix", HarnessID: "h"}},
		{"POST", "/api/v1/runs/r/cancel", "", 202, map[string]bool{"ok": true}},
		{"POST", "/api/v1/threads/w/revisions", "{}", 201, domain.Revision{ThreadID: "w", Source: domain.RevisionSourceSubmit}},
		{"POST", "/api/v1/threads/w/sync-base", "", 201, domain.Revision{ThreadID: "w", Source: domain.RevisionSourceSyncBase}},
		{"POST", "/api/v1/interactions/i/decide", `{"run_id":"r","decision":"approved_once"}`, 200, map[string]bool{"ok": true}},
		{"POST", "/api/v1/checks", `{"thread_id":"w","revision_id":"v","expected_revision_digest":"d","check_name":"lint"}`, 202, domain.Check{CheckName: "lint", RevisionID: "v", ContentDigest: "d"}},
		{"POST", "/api/v1/decisions", `{"verdict":"accept","target_digest":"t","expected_revision_digest":"d"}`, 201, domain.Decision{Verdict: "accept", TargetDigest: "t", ContentDigest: "d"}},
		{"POST", "/api/v1/deliveries", `{"op":"deliver","mode":"branch","thread_id":"w","idempotency_key":"k"}`, 202, domain.Delivery{Mode: "branch", ThreadID: "w", IdempotencyKey: "k"}},
		{"POST", "/api/v1/deliveries", `{"op":"probe","delivery_id":"del","thread_id":"w"}`, 200, domain.Delivery{ThreadID: "w", DeliveryID: "del"}},
	} {
		resp, body := l.do(t, l.cli(t, tc.method, tc.path, tc.body), tc.status, "")
		expected, err := json.Marshal(tc.want)
		if err != nil {
			t.Fatal(err)
		}
		var got, want any
		if resp.Header.Get("Content-Type") != "application/json" || json.Unmarshal([]byte(body), &got) != nil || json.Unmarshal(expected, &want) != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: got %s, want %s", tc.path, body, expected)
		}
	}
}

func TestDomainErrors(t *testing.T) {
	for _, tc := range []struct {
		code   domain.ErrorCode
		status int
	}{
		{domain.ErrCodeStaleRevision, 409}, {domain.ErrCodeThreadBusy, 409},
		{domain.ErrCodeInteractionClosed, 409}, {domain.ErrCodeTargetMoved, 409},
		{domain.ErrCodeDeliveryUncertain, 409}, {domain.ErrCodeIdempotencyConflict, 409},
		{domain.ErrCodeMainWorktreeProtected, 403}, {domain.ErrCodeNotFound, 404},
		{domain.ErrCodeSnapshotTooLarge, 413}, {domain.ErrCodeUnsupportedSnapshot, 422},
		{domain.ErrCodeStoreBusy, 503}, {domain.ErrCodeHarnessAuthUnavailable, 503},
	} {
		de := domain.WrapError(tc.code, "public message", errors.New("private cause"))
		de.Details = map[string]any{"revision": "v"}
		l := start(t, &fakeService{snapshotErr: fmt.Errorf("private wrapper: %w", de)}, Options{})
		_, body := l.do(t, l.cli(t, "GET", "/api/v1/snapshot", ""), tc.status, string(tc.code))
		var p problem
		if err := json.Unmarshal([]byte(body), &p); err != nil || p.Message != "public message" || p.Details["revision"] != "v" || strings.Contains(body, "private") {
			t.Fatal(body)
		}
	}
	l := start(t, &fakeService{snapshotErr: errors.New("internal failure detail")}, Options{})
	_, body := l.do(t, l.cli(t, "GET", "/api/v1/snapshot", ""), 500, "INTERNAL_ERROR")
	if strings.Contains(body, "internal failure detail") {
		t.Fatal(body)
	}
}

func TestSSE(t *testing.T) {
	for _, end := range []string{"disconnect", "shutdown", "source closed"} {
		t.Run(end, func(t *testing.T) {
			f := &fakeService{events: make(chan domain.LiveEvent, 3), subscribed: make(chan context.Context, 1)}
			opts := Options{}
			if end == "disconnect" {
				opts.HeartbeatInterval = 20 * time.Millisecond
			}
			// The default heartbeat is longer than the client timeout. Receiving
			// headers before sending any event therefore requires an initial flush.
			l := start(t, f, opts)
			code, _ := l.IssuePairCode()
			pair, _ := l.do(t, l.request(t, "GET", "/auth/callback?code="+code, ""), 302, "")
			req := l.request(t, "GET", "/api/v1/events", "")
			req.AddCookie(pair.Cookies()[0])
			resp, err := l.client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" || resp.Header.Get("Cache-Control") != "no-store" {
				t.Fatal(resp.Status)
			}
			ctx := <-f.subscribed
			reader := bufio.NewReader(resp.Body)
			read := func() string {
				line, err := reader.ReadString('\n')
				if err != nil {
					t.Fatal(err)
				}
				return line
			}
			if read() != ": connected\n" || read() != "\n" {
				t.Fatal("missing initial SSE comment")
			}
			f.events <- domain.LiveEvent{Kind: "delta\nevent: injected"}
			events := []domain.LiveEvent{
				{Kind: "delta", RunID: "r", Delta: "text\n\ndata: still text"},
				{Kind: "change", ThreadID: "w", Seq: 4, EventType: "run.finished"},
			}
			for _, event := range events {
				f.events <- event
			}
			heartbeat := false
			for len(events) > 0 || end == "disconnect" && !heartbeat {
				line := read()
				if line == ": keepalive\n" {
					heartbeat = true
				} else {
					if len(events) == 0 {
						t.Fatalf("unexpected SSE line %q", line)
					}
					want := events[0]
					if (want.Kind == "change" || want.Kind == "reset") && want.Seq > 0 {
						if line != fmt.Sprintf("id: %d\n", want.Seq) {
							t.Fatalf("bad SSE id %q, want id: %d", line, want.Seq)
						}
						line = read()
					}
					if line != "event: "+want.Kind+"\n" {
						t.Fatalf("bad SSE event %q", line)
					}
					data := read()
					var got domain.LiveEvent
					if !strings.HasPrefix(data, "data: ") || json.Unmarshal([]byte(data[6:]), &got) != nil || got != want {
						t.Fatal(data)
					}
					events = events[1:]
				}
				if read() != "\n" {
					t.Fatal("missing SSE delimiter")
				}
			}
			switch end {
			case "disconnect":
				if err := resp.Body.Close(); err != nil {
					t.Fatal(err)
				}
			case "shutdown":
				timeout, cancel := context.WithTimeout(t.Context(), 2*time.Second)
				defer cancel()
				if err := l.Shutdown(timeout); err != nil {
					t.Fatal(err)
				}
			case "source closed":
				close(f.events)
			}
			if end != "disconnect" {
				if _, err := io.Copy(io.Discard, reader); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
				t.Fatal("subscription not cancelled")
			}
		})
	}
}

func TestSubscribeFailure(t *testing.T) {
	l := start(t, &fakeService{subscribeErr: domain.NewError(domain.ErrCodeStoreBusy, "busy")}, Options{})
	l.do(t, l.cli(t, "GET", "/api/v1/events", ""), 503, "STORE_BUSY")
}

func TestSSESinceAndFrames(t *testing.T) {
	t.Run("rejects invalid since query param before SSE headers", func(t *testing.T) {
		f := &fakeService{events: make(chan domain.LiveEvent, 1), subscribedSince: make(chan int64, 1)}
		l := start(t, f, Options{})
		for _, path := range []string{"/api/v1/events?since=-1", "/api/v1/events?since=abc", "/api/v1/events?since=1.5"} {
			resp, _ := l.do(t, l.cli(t, "GET", path, ""), 400, "INVALID_REQUEST")
			if resp.Header.Get("Content-Type") != "application/json" {
				t.Fatalf("%s: content-type = %q, want application/json", path, resp.Header.Get("Content-Type"))
			}
		}
		select {
		case got := <-f.subscribedSince:
			t.Fatalf("SubscribeEventsSince should not be called for invalid since, got %d", got)
		default:
		}
	})

	t.Run("forwards since query and Last-Event-ID header", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			path        string
			lastEventID string
			wantSince   int64
		}{
			{"query since", "/api/v1/events?since=42", "", 42},
			{"Last-Event-ID header", "/api/v1/events", "17", 17},
			{"query takes precedence over header", "/api/v1/events?since=0", "17", 0},
			{"malformed Last-Event-ID ignored", "/api/v1/events", "not-a-number", 0},
			{"negative Last-Event-ID ignored", "/api/v1/events", "-5", 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f := &fakeService{
					events:          make(chan domain.LiveEvent, 1),
					subscribed:      make(chan context.Context, 1),
					subscribedSince: make(chan int64, 1),
				}
				l := start(t, f, Options{})
				req := l.cli(t, "GET", tc.path, "")
				if tc.lastEventID != "" {
					req.Header.Set("Last-Event-ID", tc.lastEventID)
				}
				resp, err := l.client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = resp.Body.Close() }()
				if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
					t.Fatalf("status=%d ct=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
				}
				gotSince := <-f.subscribedSince
				if gotSince != tc.wantSince {
					t.Fatalf("since = %d, want %d", gotSince, tc.wantSince)
				}
				close(f.events)
				_, _ = io.Copy(io.Discard, resp.Body)
			})
		}
	})

	t.Run("emits id only on change and reset frames with positive seq", func(t *testing.T) {
		f := &fakeService{
			events:     make(chan domain.LiveEvent, 8),
			subscribed: make(chan context.Context, 1),
		}
		l := start(t, f, Options{})
		resp, err := l.client.Do(l.cli(t, "GET", "/api/v1/events?since=10", ""))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		<-f.subscribed

		sent := []domain.LiveEvent{
			{Kind: "delta", Seq: 9, RunID: "r1", Delta: "chunk"},
			{Kind: "change", Seq: 12, ThreadID: "t1", EventType: "thread.updated"},
			{Kind: "change", Seq: 0, EventType: "harness.probed"},
			{Kind: "reset", Seq: 25, Summary: "replay_window_exceeded"},
			{Kind: "reset", Seq: 0, Summary: "cursor_ahead"},
		}
		for _, ev := range sent {
			f.events <- ev
		}
		close(f.events)

		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		blocks := strings.Split(strings.TrimSpace(string(raw)), "\n\n")
		// blocks[0] is ": connected"
		if len(blocks) != len(sent)+1 || blocks[0] != ": connected" {
			t.Fatalf("unexpected SSE output:\n%s", string(raw))
		}
		wantID := []string{"", "id: 12", "", "id: 25", ""}
		for i, want := range sent {
			lines := strings.Split(blocks[i+1], "\n")
			if wantID[i] != "" {
				if len(lines) != 3 || lines[0] != wantID[i] || lines[1] != "event: "+want.Kind || !strings.HasPrefix(lines[2], "data: ") {
					t.Fatalf("frame %d = %q, want %s + event:%s", i, blocks[i+1], wantID[i], want.Kind)
				}
			} else {
				if len(lines) != 2 || lines[0] != "event: "+want.Kind || !strings.HasPrefix(lines[1], "data: ") {
					t.Fatalf("frame %d = %q, want no id + event:%s", i, blocks[i+1], want.Kind)
				}
			}
		}
	})
}

func TestPairCodeBearerOnly(t *testing.T) {
	l := start(t, &fakeService{}, Options{})
	// CLI Bearer succeeds and returns a valid loopback callback URL.
	_, raw := l.do(t, l.cli(t, "POST", "/api/v1/pair-code", "{}"), 201, "")
	var resp struct {
		Code string `json:"code"`
		URL  string `json:"url"`
	}
	if err := json.Unmarshal([]byte(raw), &resp); err != nil || resp.Code == "" || !strings.HasPrefix(resp.URL, "http://"+l.Addr()+"/auth/callback?code=") {
		t.Fatalf("unexpected pair-code response: %s", raw)
	}
	// Browser session cookie must be rejected with 403 FORBIDDEN.
	code, _ := l.IssuePairCode()
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, Transport: &http.Transport{}, Timeout: 5 * time.Second}
	defer browser.CloseIdleConnections()
	r, err := browser.Get("http://" + l.Addr() + "/auth/callback?code=" + code)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, r.Body)
	_ = r.Body.Close()
	req, _ := http.NewRequest("POST", "http://"+l.Addr()+"/api/v1/pair-code", strings.NewReader("{}"))
	req.Header.Set("Origin", "http://"+l.Addr())
	req.Header.Set("X-AgentHub-CSRF", "1")
	out, err := browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, out.Body)
	_ = out.Body.Close()
	if out.StatusCode != 403 {
		t.Fatalf("cookie /api/v1/pair-code status = %d, want 403", out.StatusCode)
	}
}

func TestAttachmentUploadMultipart(t *testing.T) {
	l := start(t, &fakeService{}, Options{})
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "diagram.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte("png-data")); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, "http://"+l.Addr()+"/api/v1/threads/t1/attachments", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+l.bearer)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	_, raw := l.do(t, req, 201, "")
	if !strings.Contains(raw, `"storage_name":"diagram.png"`) {
		t.Fatalf("unexpected attachment upload response: %s", raw)
	}

	// Non-multipart body must return 400 INVALID_REQUEST.
	l.do(t, l.cli(t, http.MethodPost, "/api/v1/threads/t1/attachments", "{}"), 400, "INVALID_REQUEST")

	// Lightweight health probe returns environment_id, epoch, and seq.
	_, healthRaw := l.do(t, l.cli(t, http.MethodGet, "/api/v1/health", ""), 200, "")
	if !strings.Contains(healthRaw, `"ok":true`) || !strings.Contains(healthRaw, `"environment_id":"env-1"`) {
		t.Fatalf("unexpected health response: %s", healthRaw)
	}
}
