package gitadapter

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func absent(name string) bool {
	_, err := os.Lstat(name)
	return os.IsNotExist(err)
}

func idle(ctx context.Context, dir string) bool {
	admin, err := git(ctx, dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return false
	}
	for _, name := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-apply", "rebase-merge", "sequencer", "index.lock", "HEAD.lock", "BISECT_LOG"} {
		if !absent(filepath.Join(admin, name)) {
			return false
		}
	}
	return true
}

func (s targetSpec) unlocked(ctx context.Context) bool {
	dot := filepath.Join(s.RepoRoot, ".git")
	return idle(ctx, s.RepoRoot) && absent(filepath.Join(dot, "packed-refs.lock")) &&
		absent(filepath.Join(dot, s.TargetRef+".lock")) && absent(filepath.Join(dot, s.destination()+".lock"))
}

func unknown(reason string) domain.DeliveryObservation {
	return domain.DeliveryObservation{Outcome: domain.ObservationOutcomeUnknown, ErrorCode: domain.ErrCodeDeliveryUncertain, Reason: reason}
}

func notApplied() domain.DeliveryObservation {
	return domain.DeliveryObservation{Outcome: domain.ObservationOutcomeNotApplied, ErrorCode: domain.ErrCodeDeliveryNotApplied}
}

var simpleBranch = regexp.MustCompile("^[a-zA-Z0-9_./-]+$")

func (s targetSpec) applied() (domain.DeliveryObservation, error) {
	receipt := map[string]string{"commit_oid": s.Commit, "tree_oid": s.Tree, "target_ref": s.TargetRef, "target_head_before": s.Base}
	if s.Mode == domain.DeliveryModeBranch {
		name := strings.TrimPrefix(s.DeliveryBranch, "refs/heads/")
		receipt["delivery_branch"] = name
		if !simpleBranch.MatchString(name) {
			name = "'" + strings.ReplaceAll(name, "'", "'\\''") + "'"
		}
		receipt["push_hint"] = "git push -u origin " + name
	}
	raw, err := json.Marshal(receipt)
	if err != nil {
		return unknown("receipt"), err
	}
	return domain.DeliveryObservation{Outcome: domain.ObservationOutcomeApplied, ReceiptJSON: string(raw)}, nil
}

func (a *Adapter) validate(ctx context.Context, in domain.DeliveryIntent) (targetSpec, error) {
	var s targetSpec
	if len(a.roots) == 0 {
		return s, denied()
	}
	if json.Unmarshal([]byte(in.TargetSpecJSON), &s) != nil {
		return s, invalid()
	}
	repo, err := a.repository(ctx, s.RepoRoot)
	if err != nil {
		return s, err
	}
	if !same(repo, s.RepoRoot) || !oidPattern.MatchString(s.Base) || !oidPattern.MatchString(s.Tree) ||
		!oidPattern.MatchString(s.Commit) || !idPattern.MatchString(in.DeliveryID) || s.Mode != in.Mode ||
		s.key() != in.TargetKey || TargetDigest(s.Mode, s.RepoID, s.TargetRef, s.Base) != in.TargetDigest {
		return s, invalid()
	}
	if ref, err := branchRef(ctx, repo, s.TargetRef); err != nil || ref != s.TargetRef {
		return s, invalid()
	}
	switch s.Mode {
	case domain.DeliveryModeBranch:
		if ref, err := branchRef(ctx, repo, s.DeliveryBranch); err != nil || ref != s.DeliveryBranch || same(ref, s.TargetRef) {
			return s, invalid()
		}
	case domain.DeliveryModeLocalApply:
		if s.DeliveryBranch != "" {
			return s, invalid()
		}
	default:
		return s, invalid()
	}
	tree, err := git(ctx, repo, "rev-parse", "--verify", s.Commit+"^{tree}")
	if err != nil || tree != s.Tree {
		return s, invalid()
	}
	// A matching ref alone cannot establish the intended squash or its identity.
	facts, err := git(ctx, repo, "show", "-s", "--no-show-signature", "--format=%P%n%B", s.Commit)
	if err != nil || !strings.HasPrefix(facts, s.Base+"\n") ||
		!strings.HasSuffix(strings.TrimSpace(facts), "\nAgentHub-Delivery: "+in.DeliveryID) {
		return s, invalid()
	}
	return s, nil
}

func exitOne(err error) bool {
	var e *exec.ExitError
	return errors.As(err, &e) && e.ExitCode() == 1
}

// An unborn symbolic alias must never be treated as a free delivery ref.
func branchOID(ctx context.Context, dir, ref string) (string, error) {
	if _, err := git(ctx, dir, "symbolic-ref", "-q", ref); !exitOne(err) {
		return "", invalid()
	}
	if _, err := git(ctx, dir, "show-ref", "--verify", "--quiet", ref); err != nil {
		if exitOne(err) && absent(filepath.Join(dir, ".git", ref)) {
			return "", nil
		}
		return "", err
	}
	return git(ctx, dir, "rev-parse", "--verify", ref)
}

func (s targetSpec) checkedOut(ctx context.Context, oid string) bool {
	ref, err := git(ctx, s.RepoRoot, "symbolic-ref", "-q", "HEAD")
	if err != nil || ref != s.TargetRef {
		return false
	}
	head, err := git(ctx, s.RepoRoot, "rev-parse", "HEAD")
	return err == nil && head == oid
}

func (a *Adapter) ExecuteDelivery(ctx context.Context, in domain.DeliveryIntent) (domain.DeliveryObservation, error) {
	s, err := a.validate(ctx, in)
	if err != nil {
		return unknown("invalid_intent"), err
	}
	repo := s.RepoRoot
	if !s.unlocked(ctx) {
		return unknown("operation_in_progress"), domain.NewError(domain.ErrCodeTargetBusy, "Git operation in progress")
	}
	if oid, err := branchOID(ctx, repo, s.TargetRef); err != nil || oid != s.Base {
		return notApplied(), moved()
	}
	old := s.Base
	if s.Mode == domain.DeliveryModeBranch {
		current, err := branchOID(ctx, repo, s.DeliveryBranch)
		if err != nil || current != "" {
			return notApplied(), moved()
		}
		old = zeros
	} else {
		if !s.checkedOut(ctx, s.Base) {
			return notApplied(), moved()
		}
		if !checkoutSafe(ctx, repo) {
			return notApplied(), unsupported()
		}
		if !clean(ctx, repo, s.Base) {
			return notApplied(), domain.NewError(domain.ErrCodeTargetDirty, "commit or stash target edits first")
		}
		if hasIgnoredConflict(ctx, repo, s.Commit) {
			return notApplied(), domain.NewError(domain.ErrCodeTargetDirty, "ignored local file conflicts with delivery")
		}
		if _, err := git(ctx, repo, "read-tree", "-n", "-m", "-u", s.Base, s.Commit); err != nil {
			return notApplied(), domain.WrapError(domain.ErrCodeTargetDirty, "checkout preflight failed", err)
		}
		if _, err := git(ctx, repo, "read-tree", "-m", "-u", s.Base, s.Commit); err != nil {
			return unknown("checkout_interrupted"), domain.WrapError(domain.ErrCodeDeliveryUncertain, "inspect partial checkout", err)
		}
	}
	if _, err := git(ctx, repo, "update-ref", "--no-deref", "-m", in.DeliveryID, s.destination(), s.Commit, old); err != nil {
		return unknown("ref_update_failed"), domain.WrapError(domain.ErrCodeDeliveryUncertain, "inspect delivery ref", err)
	}
	return a.ProbeDelivery(ctx, in)
}

// ProbeDelivery only observes. In particular, do not refresh the index, remove
// locks, or replay an interrupted checkout, even when the ref still equals B.
func (a *Adapter) ProbeDelivery(ctx context.Context, in domain.DeliveryIntent) (domain.DeliveryObservation, error) {
	s, err := a.validate(ctx, in)
	if err != nil {
		if domain.HasCode(err, domain.ErrCodePathDenied) {
			return unknown("path_denied"), err
		}
		return unknown("cannot_verify_intent"), nil
	}
	repo := s.RepoRoot
	if !s.unlocked(ctx) {
		return unknown("operation_in_progress"), nil
	}
	oid, err := branchOID(ctx, repo, s.TargetRef)
	if err != nil {
		return unknown("target_unreadable"), nil
	}
	if s.Mode == domain.DeliveryModeBranch {
		if oid != s.Base {
			return unknown("target_moved"), nil
		}
		branch, err := branchOID(ctx, repo, s.DeliveryBranch)
		if err != nil {
			return unknown("delivery_ref_unreadable"), nil
		}
		if branch == s.Commit {
			return s.applied()
		}
		if branch != "" {
			return unknown("delivery_ref_moved"), nil
		}
	} else if oid != s.Base && oid != s.Commit || !s.checkedOut(ctx, oid) {
		return unknown("checkout_moved"), nil
	}
	if !clean(ctx, repo, oid) || !s.unlocked(ctx) {
		return unknown("checkout_mismatch"), nil
	}
	current, err := git(ctx, repo, "rev-parse", "--verify", s.TargetRef)
	if err != nil || current != oid {
		return unknown("target_moved"), nil
	}
	if s.Mode == domain.DeliveryModeLocalApply {
		if !s.checkedOut(ctx, oid) {
			return unknown("checkout_moved"), nil
		}
		if oid == s.Commit {
			return s.applied()
		}
	} else if branch, err := branchOID(ctx, repo, s.DeliveryBranch); err != nil || branch != "" {
		return unknown("delivery_ref_moved"), nil
	}
	for _, ev := range in.PhaseEvents {
		if ev.EventType == "delivery.ref_pending" {
			return unknown("ref_pending"), nil
		}
	}
	return notApplied(), nil
}
