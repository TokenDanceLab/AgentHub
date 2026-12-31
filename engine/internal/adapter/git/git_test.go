package gitadapter

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func checkCode(t *testing.T, err error, want domain.ErrorCode) {
	t.Helper()
	if !domain.HasCode(err, want) {
		t.Fatalf("got %v, want %s", err, want)
	}
}
func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...) // #nosec G204 -- fixture commands in temporary repositories.
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=1700000000 +0000", "GIT_COMMITTER_DATE=1700000000 +0000", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
func put(t *testing.T, dir, name, data string) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(dir, name), []byte(data), 0600))
}
func read(t *testing.T, dir, name string) string {
	t.Helper()
	root, err := os.OpenRoot(dir)
	must(t, err)
	defer root.Close()
	data, err := root.ReadFile(name)
	must(t, err)
	return string(data)
}

type fixture struct {
	a          *Adapter
	repo, work string
	ref        domain.WorktreeRef
}

func newRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	run(t, repo, "init", "-q", "-b", "main")
	run(t, repo, "config", "user.name", "test")
	run(t, repo, "config", "user.email", "test@localhost")
	run(t, repo, "config", "core.autocrlf", "false")
	put(t, repo, "file", "one\ntwo\nthree\n")
	put(t, repo, "kept", "unchanged\n")
	run(t, repo, "add", "file", "kept")
	run(t, repo, "commit", "-qm", "base")
	return repo
}
func setup(t *testing.T) fixture {
	t.Helper()
	repo := newRepo(t)
	a := New(AdapterConfig{Allowlist: []string{repo}, SnapshotRoot: t.TempDir()})
	ref, err := a.PrepareWorktree(t.Context(), domain.WorktreeSpec{RepoRoot: repo, ThreadID: "work1", BaseRef: "main", AllowlistRoot: repo})
	must(t, err)
	return fixture{a, repo, ref.WorktreePath, ref}
}
func (f fixture) snapshot(t *testing.T) domain.Snapshot {
	t.Helper()
	s, err := f.a.ComputeRevision(t.Context(), f.ref)
	must(t, err)
	if s.Format != "AHG1" || !digestPattern.MatchString(s.ContentDigest) {
		t.Fatalf("invalid snapshot %+v", s)
	}
	return s
}
func (f fixture) request(s domain.Snapshot, mode domain.DeliveryMode) domain.DeliveryRequest {
	return domain.DeliveryRequest{DeliveryID: "delivery1", ThreadID: "work1", RevisionID: "v1", ProjectID: "r", RepoRoot: f.repo, Mode: mode, TargetBranch: "main", ContentDigest: s.ContentDigest}
}
func (f fixture) plan(t *testing.T, s domain.Snapshot, mode domain.DeliveryMode) (domain.DeliveryPlan, domain.DeliveryIntent) {
	t.Helper()
	req := f.request(s, mode)
	p, err := f.a.PlanDelivery(t.Context(), req)
	must(t, err)
	if p.TargetDigest != TargetDigest(mode, "r", "refs/heads/main", s.BaseCommit) || p.BaseCommit != s.BaseCommit {
		t.Fatalf("target binding %+v", p)
	}
	return p, domain.DeliveryIntent{DeliveryID: req.DeliveryID, ThreadID: req.ThreadID, RevisionID: req.RevisionID, ContentDigest: s.ContentDigest, Mode: mode, TargetKey: p.TargetKey, TargetDigest: p.TargetDigest, TargetSpecJSON: p.TargetSpecJSON}
}
func (f fixture) observe(t *testing.T, in domain.DeliveryIntent, want domain.ObservationOutcome) {
	t.Helper()
	before := read(t, f.repo, ".git/index")
	head := run(t, f.repo, "show-ref")
	data := read(t, f.repo, "file")
	for range 2 {
		obs, err := f.a.ProbeDelivery(t.Context(), in)
		must(t, err)
		if obs.Outcome != want || want == domain.ObservationOutcomeUnknown && obs.ErrorCode != domain.ErrCodeDeliveryUncertain ||
			want == domain.ObservationOutcomeApplied && !json.Valid([]byte(obs.ReceiptJSON)) {
			t.Fatalf("probe %+v, want %s", obs, want)
		}
	}
	if read(t, f.repo, ".git/index") != before || read(t, f.repo, "file") != data || run(t, f.repo, "show-ref") != head {
		t.Fatal("probe modified target state")
	}
}

func TestF03AHG1RestoredMtimeAndFrozenDiff(t *testing.T) {
	t.Parallel()
	f := setup(t)
	empty := f.snapshot(t)
	if empty.Summary.FilesChanged != 0 {
		t.Fatal(empty)
	}
	objects, err := os.ReadDir(filepath.Join(f.a.snapshots, "objects"))
	must(t, err)
	if len(objects) != 0 {
		t.Fatal("unchanged files were archived")
	}
	put(t, f.work, "file", "one\nTWO\nthree\n")
	v1 := f.snapshot(t)
	// Independent AHG1 vector for the fixed Git base and one unstaged edit.
	if v1.ContentDigest != "b5f46c1d245c1cee819ac1bd99fea0d84bf759f00a874b9b63652f3e7137411c" {
		t.Fatalf("AHG1 vector mismatch: %+v", v1)
	}
	if f.snapshot(t).ContentDigest != v1.ContentDigest {
		t.Fatal("nondeterministic digest")
	}
	path := filepath.Join(f.work, "file")
	info, err := os.Stat(path)
	must(t, err)
	put(t, f.work, "file", "one\nTWo\nthree\n")
	must(t, os.Chtimes(path, info.ModTime(), info.ModTime()))
	now, err := os.Stat(path)
	must(t, err)
	if !now.ModTime().Equal(info.ModTime()) || now.Size() != info.Size() {
		t.Fatal("fixture mtime or size changed")
	}
	v2 := f.snapshot(t)
	if v1.ContentDigest == v2.ContentDigest {
		t.Fatal("one-byte edit missed")
	}
	put(t, f.work, "file", "one\r\nTWo\r\nthree\r\n")
	crlf := f.snapshot(t)
	if crlf.ContentDigest == v2.ContentDigest {
		t.Fatal("CRLF normalized")
	}
	put(t, f.work, "raw.bin", "abc\x00xyz")
	put(t, f.work, "long", strings.Repeat("line\n", 30000))
	must(t, os.Remove(filepath.Join(f.work, "kept")))
	s := f.snapshot(t)
	d, err := f.a.DiffRevision(t.Context(), domain.DiffRequest{ContentDigest: s.ContentDigest})
	must(t, err)
	if len(d.Files) != 4 || d.Files[1].Change != "deleted" || d.Files[1].Deletions != 1 || !d.Files[2].Truncated || len(d.Files[2].Patch) > patchLimit ||
		d.Files[2].Additions != 30000 || !d.Files[3].Binary || d.Files[3].Patch != "" {
		t.Fatalf("incorrect file stats: %+v", s.Summary)
	}
	old, err := f.a.DiffRevision(t.Context(), domain.DiffRequest{ContentDigest: v1.ContentDigest})
	must(t, err)
	if len(old.Files) != 1 || old.Files[0].Additions != 1 || old.Files[0].Deletions != 1 || !strings.Contains(old.Files[0].Patch, "-two\n+TWO\n") {
		t.Fatalf("frozen diff %+v", old)
	}
	if run(t, f.repo, "rev-parse", "HEAD") != f.ref.BaseCommit {
		t.Fatal("target moved")
	}
}

func TestAHG1IndexOnlyAndUnsupportedGitlink(t *testing.T) {
	t.Parallel()
	f := setup(t)
	empty := f.snapshot(t)
	put(t, f.work, "file", "staged")
	run(t, f.work, "add", "file")
	put(t, f.work, "file", read(t, f.repo, "file"))
	staged := f.snapshot(t)
	if staged.ContentDigest == empty.ContentDigest || staged.Summary.FilesChanged != 0 {
		t.Fatal("index-only state lost")
	}
	_, err := f.a.PlanDelivery(t.Context(), f.request(staged, domain.DeliveryModeBranch))
	checkCode(t, err, domain.ErrCodeEmptyDelivery)
	run(t, f.work, "update-index", "--add", "--cacheinfo", "160000,"+f.ref.BaseCommit+",module")
	_, err = f.a.ComputeRevision(t.Context(), f.ref)
	checkCode(t, err, domain.ErrCodeUnsupportedSnapshot)
}

func TestF04BranchDelivery(t *testing.T) {
	t.Parallel()
	f := setup(t)
	if TargetDigest(domain.DeliveryModeBranch, "r", "refs/heads/main", zeros) != "5808bc995be7e9c36562a7286a859de88e4e37928462dfd2a743411148366d88" {
		t.Fatal("AHT1 encoding")
	}
	put(t, f.work, "file", "approved\r\n")
	put(t, f.work, "new file", "added\n")
	must(t, os.Remove(filepath.Join(f.work, "kept")))
	s := f.snapshot(t)
	put(t, f.work, "file", "later change")
	p, in := f.plan(t, s, domain.DeliveryModeBranch)
	f.observe(t, in, domain.ObservationOutcomeNotApplied)
	obs, err := f.a.ExecuteDelivery(t.Context(), in)
	must(t, err)
	var receipt map[string]string
	must(t, json.Unmarshal([]byte(obs.ReceiptJSON), &receipt))
	if obs.Outcome != domain.ObservationOutcomeApplied || receipt["push_hint"] != "git push -u origin agenthub/work1" || receipt["tree_oid"] != p.ExpectedTree || receipt["commit_oid"] != p.CommitOID {
		t.Fatal(obs)
	}
	branch := "refs/heads/agenthub/work1"
	if run(t, f.repo, "rev-parse", branch) != p.CommitOID || run(t, f.repo, "rev-parse", branch+"^") != p.BaseCommit ||
		run(t, f.repo, "rev-parse", branch+"^{tree}") != p.ExpectedTree || run(t, f.repo, "rev-parse", "main") != p.BaseCommit ||
		!strings.Contains(run(t, f.repo, "log", "-1", "--format=%B", branch), "AgentHub-Delivery: delivery1") ||
		run(t, f.repo, "ls-tree", "--name-only", branch) != "file\nnew file" || run(t, f.repo, "rev-parse", branch+":file") != run(t, f.repo, "hash-object", "--no-filters", filepath.Join(f.a.snapshots, "objects", sum([]byte("approved\r\n")))) {
		t.Fatal("unexpected squash commit")
	}
	f.observe(t, in, domain.ObservationOutcomeApplied)
	run(t, f.repo, "update-ref", branch, p.BaseCommit, p.CommitOID)
	f.observe(t, in, domain.ObservationOutcomeUnknown)
	_, err = f.a.ExecuteDelivery(t.Context(), in)
	checkCode(t, err, domain.ErrCodeTargetMoved)
	if run(t, f.repo, "rev-parse", branch) != p.BaseCommit {
		t.Fatal("overwrote conflicting branch")
	}
}

func TestF04LocalApplyInterrupted(t *testing.T) {
	t.Parallel()
	f := setup(t)
	put(t, f.work, "file", "approved\n")
	p, in := f.plan(t, f.snapshot(t), domain.DeliveryModeLocalApply)
	f.observe(t, in, domain.ObservationOutcomeNotApplied)
	pending := in
	pending.PhaseEvents = []domain.Event{{EventType: "delivery.ref_pending"}}
	f.observe(t, pending, domain.ObservationOutcomeUnknown)
	put(t, f.repo, ".git/MERGE_HEAD", p.BaseCommit+"\n")
	f.observe(t, in, domain.ObservationOutcomeUnknown)
	must(t, os.Remove(filepath.Join(f.repo, ".git/MERGE_HEAD")))
	put(t, f.repo, ".git/index.lock", "preserve")
	f.observe(t, in, domain.ObservationOutcomeUnknown)
	if read(t, f.repo, ".git/index.lock") != "preserve" {
		t.Fatal("lock modified")
	}
	must(t, os.Remove(filepath.Join(f.repo, ".git/index.lock")))
	run(t, f.repo, "read-tree", p.CommitOID)
	f.observe(t, in, domain.ObservationOutcomeUnknown)
	put(t, f.repo, "file", "appro")
	f.observe(t, in, domain.ObservationOutcomeUnknown)
	put(t, f.repo, "file", "approved\n")
	f.observe(t, in, domain.ObservationOutcomeUnknown)
	run(t, f.repo, "update-ref", "refs/heads/main", p.CommitOID, p.BaseCommit)
	f.observe(t, in, domain.ObservationOutcomeApplied)
	put(t, f.repo, "file", "Approved\n")
	f.observe(t, in, domain.ObservationOutcomeUnknown)
}

func TestF04LocalApplyAndSyncBase(t *testing.T) {
	t.Parallel()
	f := setup(t)
	put(t, f.work, "file", "approved\n")
	put(t, f.work, "added", "hello\n")
	s := f.snapshot(t)
	_, in := f.plan(t, s, domain.DeliveryModeLocalApply)
	put(t, f.repo, "file", "dirty\n")
	_, err := f.a.ExecuteDelivery(t.Context(), in)
	checkCode(t, err, domain.ErrCodeTargetDirty)
	if read(t, f.repo, "file") != "dirty\n" {
		t.Fatal("overwrote edits")
	}
	run(t, f.repo, "restore", "file")
	put(t, f.repo, "other", "new base")
	run(t, f.repo, "add", "other")
	run(t, f.repo, "commit", "-qm", "move target")
	_, err = f.a.ExecuteDelivery(t.Context(), in)
	checkCode(t, err, domain.ErrCodeTargetMoved)
	_, err = f.a.PlanDelivery(t.Context(), f.request(s, domain.DeliveryModeLocalApply))
	checkCode(t, err, domain.ErrCodeTargetMoved)
	_, err = f.a.SyncBase(t.Context(), f.ref, "main")
	checkCode(t, err, domain.ErrCodeThreadBusy)
	run(t, f.work, "add", "file", "added")
	run(t, f.work, "commit", "-qm", "thread")
	base, err := f.a.SyncBase(t.Context(), f.ref, "main")
	must(t, err)
	if base != run(t, f.repo, "rev-parse", "HEAD") || read(t, f.work, "other") != "new base" {
		t.Fatal("base not synced")
	}
	f.ref.BaseCommit = base
	p, in := f.plan(t, f.snapshot(t), domain.DeliveryModeLocalApply)
	obs, err := f.a.ExecuteDelivery(t.Context(), in)
	must(t, err)
	if obs.Outcome != domain.ObservationOutcomeApplied || run(t, f.repo, "rev-parse", "HEAD") != p.CommitOID ||
		read(t, f.repo, "file") != "approved\n" || read(t, f.repo, "added") != "hello\n" || run(t, f.repo, "write-tree") != p.ExpectedTree {
		t.Fatal(obs)
	}
	f.observe(t, in, domain.ObservationOutcomeApplied)
}

func TestSyncBaseConflictAborts(t *testing.T) {
	t.Parallel()
	f := setup(t)
	put(t, f.work, "file", "ours\n")
	run(t, f.work, "commit", "-am", "thread")
	before := run(t, f.work, "rev-parse", "HEAD")
	put(t, f.repo, "file", "theirs\n")
	run(t, f.repo, "commit", "-am", "target")
	_, err := f.a.SyncBase(t.Context(), f.ref, "main")
	checkCode(t, err, domain.ErrCodeTargetMoved)
	if run(t, f.work, "rev-parse", "HEAD") != before || read(t, f.work, "file") != "ours\n" || !idle(t.Context(), f.work) ||
		run(t, f.work, "branch", "--show-current") != f.ref.BranchName || run(t, f.work, "status", "--porcelain") != "" {
		t.Fatal("rebase left partial state")
	}
}

func TestF05AllowlistAndMainProtection(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	snapshots := filepath.Join(t.TempDir(), "private")
	empty := New(AdapterConfig{SnapshotRoot: snapshots})
	a := New(AdapterConfig{Allowlist: []string{repo}, SnapshotRoot: snapshots})
	ctx := t.Context()
	before := run(t, repo, "show-ref")
	spec := domain.WorktreeSpec{RepoRoot: repo, ThreadID: "work1", BaseRef: "main"}
	main := domain.WorktreeRef{RepoRoot: repo, WorktreePath: repo}
	_, err := empty.PrepareWorktree(ctx, spec)
	checkCode(t, err, domain.ErrCodePathDenied)
	_, err = empty.ComputeRevision(ctx, main)
	checkCode(t, err, domain.ErrCodePathDenied)
	_, err = empty.SyncBase(ctx, main, "main")
	checkCode(t, err, domain.ErrCodePathDenied)
	checkCode(t, empty.CleanupWorktree(ctx, main, false), domain.ErrCodePathDenied)
	_, err = empty.DiffRevision(ctx, domain.DiffRequest{})
	checkCode(t, err, domain.ErrCodePathDenied)
	_, err = empty.PlanDelivery(ctx, domain.DeliveryRequest{RepoRoot: repo})
	checkCode(t, err, domain.ErrCodePathDenied)
	_, err = empty.ExecuteDelivery(ctx, domain.DeliveryIntent{})
	checkCode(t, err, domain.ErrCodePathDenied)
	_, err = empty.ProbeDelivery(ctx, domain.DeliveryIntent{})
	checkCode(t, err, domain.ErrCodePathDenied)
	checkCode(t, a.CleanupWorktree(ctx, main, false), domain.ErrCodeMainWorktreeProtected)
	outside := newRepo(t)
	outsideRefs := run(t, outside, "show-ref")
	spec.AllowlistRoot = outside
	_, err = a.PrepareWorktree(ctx, spec)
	checkCode(t, err, domain.ErrCodePathDenied)
	spec.RepoRoot = outside
	_, err = a.PrepareWorktree(ctx, spec)
	checkCode(t, err, domain.ErrCodePathDenied)
	spec.RepoRoot, spec.AllowlistRoot, spec.ThreadID = repo, repo, "../x"
	_, err = a.PrepareWorktree(ctx, spec)
	checkCode(t, err, domain.ErrCodePathDenied)
	if run(t, repo, "show-ref") != before || run(t, outside, "show-ref") != outsideRefs || !absent(snapshots) ||
		!absent(filepath.Join(repo, ".agenthub-worktrees")) || !absent(filepath.Join(outside, ".agenthub-worktrees")) {
		t.Fatal("denied operations mutated disk or refs")
	}
}

func TestF05SymlinkEscape(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	outside := t.TempDir()
	before := run(t, repo, "show-ref")
	snapshots := filepath.Join(t.TempDir(), "private")
	a := New(AdapterConfig{Allowlist: []string{repo}, SnapshotRoot: snapshots})
	parent := filepath.Join(repo, ".agenthub-worktrees")
	must(t, os.Symlink(outside, parent))
	spec := domain.WorktreeSpec{RepoRoot: repo, ThreadID: "work1"}
	_, err := a.PrepareWorktree(t.Context(), spec)
	checkCode(t, err, domain.ErrCodePathDenied)
	if run(t, repo, "show-ref") != before || !absent(filepath.Join(outside, "work1")) {
		t.Fatal("escaped worktree creation")
	}
	must(t, os.Remove(parent))
	alias := filepath.Join(repo, "alias")
	must(t, os.Symlink(repo, alias))
	checkCode(t, a.CleanupWorktree(t.Context(), domain.WorktreeRef{RepoRoot: repo, WorktreePath: alias}, false), domain.ErrCodeMainWorktreeProtected)
	must(t, os.Remove(alias))
	ref, err := a.PrepareWorktree(t.Context(), spec)
	must(t, err)
	before = run(t, repo, "show-ref")
	link := filepath.Join(ref.WorktreePath, "link")
	rel, err := filepath.Rel(ref.WorktreePath, filepath.Join(repo, "file"))
	must(t, err)
	for _, target := range []string{rel, filepath.Join(repo, "file"), "missing"} {
		must(t, os.Symlink(target, link))
		_, err = a.ComputeRevision(t.Context(), ref)
		checkCode(t, err, domain.ErrCodePathDenied)
		if !absent(snapshots) || run(t, repo, "show-ref") != before || read(t, repo, "file") != "one\ntwo\nthree\n" {
			t.Fatal("denied snapshot mutated disk or refs")
		}
		must(t, os.Remove(link))
	}
	must(t, os.Symlink("file", link))
	s, err := a.ComputeRevision(t.Context(), ref)
	must(t, err)
	if s.Summary.Added != 1 || read(t, snapshots, filepath.Join("objects", sum([]byte("file")))) != "file" {
		t.Fatal("relative link was dereferenced")
	}
}

func TestF05CleanupOnlyManagedCleanWorktree(t *testing.T) {
	t.Parallel()
	f := setup(t)
	before := run(t, f.repo, "show-ref")
	fake := f.ref
	fake.WorktreePath = filepath.Join(f.repo, ".agenthub-worktrees", "fake")
	fake.BranchName = "agenthub/thread-fake"
	must(t, os.Mkdir(fake.WorktreePath, 0700))
	put(t, fake.WorktreePath, "mine", "keep")
	checkCode(t, f.a.CleanupWorktree(t.Context(), fake, false), domain.ErrCodePathDenied)
	put(t, f.work, "pending", "edits")
	if err := f.a.CleanupWorktree(t.Context(), f.ref, false); err == nil {
		t.Fatal("dirty worktree removed")
	}
	if read(t, fake.WorktreePath, "mine") != "keep" || read(t, f.work, "pending") != "edits" || run(t, f.repo, "show-ref") != before {
		t.Fatal("cleanup mutated protected state")
	}
	must(t, os.Remove(filepath.Join(f.work, "pending")))
	must(t, f.a.CleanupWorktree(t.Context(), f.ref, false))
	if !absent(f.work) || read(t, f.repo, "kept") != "unchanged\n" {
		t.Fatal("incorrect worktree cleanup")
	}
}

func TestFrozenBinaryAndCorruptObject(t *testing.T) {
	t.Parallel()
	f := setup(t)
	prefix := "no\x00text\n" + strings.Repeat("context\n", 20)
	put(t, f.work, "file", prefix+"old\n")
	run(t, f.work, "commit", "-am", "binary base")
	f.ref.BaseCommit = run(t, f.work, "rev-parse", "HEAD")
	put(t, f.work, "file", prefix+"new\n")
	s := f.snapshot(t)
	req := domain.DiffRequest{ContentDigest: s.ContentDigest}
	diff, err := f.a.DiffRevision(t.Context(), req)
	must(t, err)
	if len(diff.Files) != 1 || !diff.Files[0].Binary || diff.Files[0].Patch != "" {
		t.Fatal("missed NUL outside diff hunk")
	}
	put(t, f.a.snapshots, filepath.Join("objects", sum([]byte(prefix+"new\n"))), "tampered")
	_, err = f.a.DiffRevision(t.Context(), req)
	checkCode(t, err, domain.ErrCodeUnsupportedSnapshot)
	// Plan against the work branch so the target head matches the binary snapshot base.
	request := f.request(s, domain.DeliveryModeBranch)
	request.TargetBranch = f.ref.BranchName
	_, err = f.a.PlanDelivery(t.Context(), request)
	checkCode(t, err, domain.ErrCodeUnsupportedSnapshot)
}

func TestF05OversizeAndRedirectedCheckout(t *testing.T) {
	t.Parallel()
	f := setup(t)
	put(t, f.work, "large", "")
	must(t, os.Truncate(filepath.Join(f.work, "large"), fileLimit+1))
	_, err := f.a.ComputeRevision(t.Context(), f.ref)
	checkCode(t, err, domain.ErrCodeSnapshotTooLarge)
	outside := t.TempDir()
	run(t, f.repo, "config", "core.worktree", outside)
	_, err = f.a.PrepareWorktree(t.Context(), domain.WorktreeSpec{RepoRoot: f.repo, ThreadID: "other"})
	checkCode(t, err, domain.ErrCodePathDenied)
	if !absent(filepath.Join(f.repo, ".agenthub-worktrees", "other")) || !absent(filepath.Join(outside, ".agenthub-worktrees")) {
		t.Fatal("created redirected checkout")
	}
}

func TestAutoCRLFWorktreeCleanAndIgnoredConflictBlocked(t *testing.T) {
	t.Parallel()
	f := setup(t)
	run(t, f.repo, "config", "core.autocrlf", "true")
	ref2, err := f.a.PrepareWorktree(t.Context(), domain.WorktreeSpec{RepoRoot: f.repo, ThreadID: "lf-check", BaseRef: "main"})
	must(t, err)
	if !clean(t.Context(), ref2.WorktreePath, ref2.BaseCommit) {
		t.Fatal("new worktree dirty under core.autocrlf=true")
	}

	// Set up .gitignore covering local-config and unrelated.log on main.
	put(t, f.repo, ".gitignore", "local-config\nunrelated.log\n")
	run(t, f.repo, "add", ".gitignore")
	run(t, f.repo, "commit", "-m", "ignore local files")
	baseAfterIgnore, err := f.a.SyncBase(t.Context(), f.ref, "main")
	must(t, err)
	f.ref.BaseCommit = baseAfterIgnore

	// Worktree introduces tracked local-config; main checkout has an untracked ignored local-config + unrelated.log.
	put(t, f.work, "local-config", "from-agent\n")
	run(t, f.work, "add", "-f", "local-config")
	s := f.snapshot(t)
	put(t, f.repo, "local-config", "user-secret-config\n")
	put(t, f.repo, "unrelated.log", "keep-me\n")

	_, intent := f.plan(t, s, domain.DeliveryModeLocalApply)
	obs, err := f.a.ExecuteDelivery(t.Context(), intent)
	checkCode(t, err, domain.ErrCodeTargetDirty)
	if obs.Outcome != domain.ObservationOutcomeNotApplied {
		t.Fatalf("expected not_applied on ignored conflict, got %+v", obs)
	}
	if read(t, f.repo, "local-config") != "user-secret-config\n" || read(t, f.repo, "unrelated.log") != "keep-me\n" {
		t.Fatal("ignored local file modified despite conflict")
	}

	// SyncBase must also refuse to overwrite a conflicting ignored file in the worktree.
	put(t, f.repo, "from-main", "tracked-on-main\n")
	run(t, f.repo, "add", "from-main")
	run(t, f.repo, "commit", "-m", "add from-main")
	put(t, ref2.WorktreePath, ".gitignore", "from-main\n")
	run(t, ref2.WorktreePath, "add", ".gitignore")
	run(t, ref2.WorktreePath, "commit", "-m", "ignore from-main")
	put(t, ref2.WorktreePath, "from-main", "worktree-ignored-local\n")
	_, err = f.a.SyncBase(t.Context(), ref2, "main")
	checkCode(t, err, domain.ErrCodeThreadBusy)
	if read(t, ref2.WorktreePath, "from-main") != "worktree-ignored-local\n" {
		t.Fatal("SyncBase overwrote ignored worktree file")
	}
}

func TestWorktreeUsesOnlyLocalBranchCommit(t *testing.T) {
	repo := newRepo(t)
	a := New(AdapterConfig{Allowlist: []string{repo}})
	run(t, repo, "tag", "main")
	run(t, repo, "tag", "release")
	run(t, repo, "tag", "refs/heads/fake")
	run(t, repo, "commit", "--allow-empty", "-qm", "advance")
	spec := domain.WorktreeSpec{RepoRoot: repo, ThreadID: "target"}
	for _, base := range []string{"fake", "release", "main~1"} {
		spec.BaseRef = base
		if _, err := a.PrepareWorktree(t.Context(), spec); err == nil {
			t.Fatalf("accepted non-branch %q", base)
		}
	}
	spec.BaseRef = "main"
	ref, err := a.PrepareWorktree(t.Context(), spec)
	must(t, err)
	if ref.BaseCommit != strings.TrimSpace(run(t, repo, "rev-parse", "HEAD")) {
		t.Fatal("a tag shadowed the target branch")
	}
}
