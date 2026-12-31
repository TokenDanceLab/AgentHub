package gitadapter

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type targetSpec struct {
	Mode           domain.DeliveryMode `json:"mode"`
	ProjectID      string              `json:"project_id"`
	RepoRoot       string              `json:"repo_root"`
	TargetRef      string              `json:"target_ref"`
	DeliveryBranch string              `json:"delivery_branch"`
	Base           string              `json:"target_head_before"`
	Tree           string              `json:"expected_tree"`
	Commit         string              `json:"commit_oid"`
}

func (s targetSpec) destination() string {
	if s.Mode == domain.DeliveryModeBranch {
		return s.DeliveryBranch
	}
	return s.TargetRef
}

func (s targetSpec) key() string {
	common := filepath.Join(s.RepoRoot, ".git")
	if runtime.GOOS == "windows" {
		common = strings.ToLower(common)
	}
	return "git:" + sum([]byte(common)) + ":" + s.destination()
}

func (a *Adapter) writeBlob(ctx context.Context, repo string, s state) (string, error) {
	f, err := os.Open(a.objectPath(s)) // #nosec G304 -- SHA-256 from the verified frozen manifest.
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	cmd := command(ctx, repo, "hash-object", "-w", "--stdin", "--no-filters")
	cmd.Stdin = io.TeeReader(io.LimitReader(f, fileLimit+1), h)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	oid := strings.TrimSpace(string(out))
	if !oidPattern.MatchString(oid) || hex.EncodeToString(h.Sum(nil)) != s.Hash {
		return "", unsupported()
	}
	return oid, nil
}

const zeros = "0000000000000000000000000000000000000000"

func (a *Adapter) buildTree(ctx context.Context, repo string, m manifest) (string, error) {
	tmp, err := os.MkdirTemp(a.snapshots, "index-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	index := func(in io.Reader, args ...string) (string, error) {
		cmd := command(ctx, repo, args...)
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+filepath.Join(tmp, "index"))
		cmd.Stdin = in
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	if _, err := index(nil, "read-tree", m.Base); err != nil {
		return "", err
	}
	// Remove first to support crossing a file/directory boundary.
	var remove, add bytes.Buffer
	for _, e := range m.Entries {
		if e.B == e.W {
			continue
		}
		if e.W.Mode == "" {
			fmt.Fprintf(&remove, "0 %s\t%s%c", zeros, e.Path, 0)
			continue
		}
		oid, err := a.writeBlob(ctx, repo, e.W)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&add, "%s %s\t%s%c", e.W.Mode, oid, e.Path, 0)
	}
	if _, err := index(io.MultiReader(&remove, &add), "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	return index(nil, "write-tree")
}

func (a *Adapter) PlanDelivery(ctx context.Context, req domain.DeliveryRequest) (domain.DeliveryPlan, error) {
	var zero domain.DeliveryPlan
	repo, err := a.Repository(ctx, req.RepoRoot)
	if err != nil {
		return zero, err
	}
	if !idPattern.MatchString(req.DeliveryID) || req.ProjectID == "" {
		return zero, invalid()
	}
	m, err := a.load(req.ContentDigest)
	if err != nil {
		return zero, err
	}
	if !slices.ContainsFunc(m.Entries, func(e entry) bool { return e.B != e.W }) {
		return zero, domain.NewError(domain.ErrCodeEmptyDelivery, "snapshot matches its base")
	}
	target, err := branchRef(ctx, repo, req.TargetBranch)
	if err != nil {
		return zero, err
	}
	s := targetSpec{Mode: req.Mode, ProjectID: req.ProjectID, RepoRoot: repo, TargetRef: target, Base: m.Base}
	switch req.Mode {
	case domain.DeliveryModeBranch:
		branch := req.DeliveryBranch
		if branch == "" {
			if !idPattern.MatchString(req.ThreadID) {
				return zero, invalid()
			}
			prefix := strings.TrimSpace(req.BranchPrefix)
			if prefix == "" {
				prefix = "agenthub/"
			}
			branch = prefix + req.ThreadID
		}
		s.DeliveryBranch, err = branchRef(ctx, repo, branch)
		if err != nil || same(s.DeliveryBranch, target) {
			return zero, invalid()
		}
	case domain.DeliveryModeLocalApply:
	default:
		return zero, invalid()
	}
	if current, err := git(ctx, repo, "rev-parse", "--verify", target); err != nil || current != s.Base {
		return zero, moved()
	}
	s.Tree, err = a.buildTree(ctx, repo, m)
	if err != nil {
		return zero, err
	}
	message := "AgentHub delivery\n\nAgentHub-Delivery: " + req.DeliveryID
	s.Commit, err = git(ctx, repo, "commit-tree", s.Tree, "-p", s.Base, "-m", message)
	if err != nil {
		return zero, err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return zero, err
	}
	return domain.DeliveryPlan{TargetKey: s.key(), TargetDigest: TargetDigest(s.Mode, s.ProjectID, s.TargetRef, s.Base),
		TargetSpecJSON: string(data), CommitOID: s.Commit, ExpectedTree: s.Tree, BaseCommit: s.Base}, nil
}
