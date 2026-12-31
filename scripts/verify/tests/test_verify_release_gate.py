#!/usr/bin/env python3
"""Self-tests for the release gate's structural policy checks.

The gate asserts workflow structure (v* tag trigger, protected release-gate
environment invoking the verifier, uploader binding). Workflow syntax and shell
semantics belong to actionlint and review, so these tests do not re-implement
a shell interpreter.
"""

import importlib.util
import os
import shutil
import subprocess
import sys
import tempfile
import unittest

REPO_ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))))
VERIFIER_PATH = os.path.join(REPO_ROOT, "scripts", "release", "verify-release-gate.py")


def load_verifier():
    sys.path.insert(0, os.path.dirname(VERIFIER_PATH))
    spec = importlib.util.spec_from_file_location("agenthub_verify_release_gate", VERIFIER_PATH)
    if spec is None or spec.loader is None:
        raise AssertionError(f"could not load verifier: {VERIFIER_PATH}")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


GATE = load_verifier()

RELEASE = """name: Release
on:
  push:
    tags: ['v*']
jobs:
  release-gate:
    environment: release
    steps:
      - run: python scripts/release/verify-release-gate.py -RepoRoot . -SkipRefCheck
  release:
    permissions:
      contents: write
    steps:
      - run: python scripts/release/publish-workbench.py --check
      - uses: softprops/action-gh-release@4b16ca36ffa01f3b44351ceb81325d21f48602d5
        with:
          fail_on_unmatched_files: true
          draft: true
          overwrite_files: false
          tag_name: ${{ github.ref_name }}
          prerelease: ${{ contains(github.ref_name, '-') }}
      - run: python scripts/release/publish-workbench.py --draft-id "$DRAFT_ID"
"""


class ReleaseGatePolicyTests(unittest.TestCase):
    def setUp(self):
        GATE.ready.clear()
        GATE.warnings.clear()
        GATE.blockers.clear()
        self.original_root = GATE.REPO_ROOT

    def tearDown(self):
        GATE.REPO_ROOT = self.original_root

    def fixture(self, files):
        root = tempfile.mkdtemp(prefix="agenthub-release-gate-")
        self.addCleanup(shutil.rmtree, root, True)
        for relative, content in files.items():
            path = os.path.join(root, relative.replace("/", os.sep))
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with open(path, "w", encoding="utf-8", newline="\n") as handle:
                handle.write(content)
        return root

    def check(self, release_yaml):
        GATE.REPO_ROOT = self.fixture({".github/workflows/release.yml": release_yaml})
        GATE.assert_workflow_policy(GATE.REPO_ROOT)
        return GATE.blockers

    def assert_blocked(self, blockers, *needles):
        text = "\n".join(blockers)
        for needle in needles:
            self.assertTrue(any(needle in blocker for blocker in blockers), f"{needle!r} not in {text!r}")

    def test_repository_passes(self):
        GATE.REPO_ROOT = REPO_ROOT
        GATE.assert_workflow_policy(REPO_ROOT)
        self.assertEqual(GATE.blockers, [])

    def test_minimal_fixture_passes(self):
        self.assertEqual(self.check(RELEASE), [])

    def test_missing_release_surface_is_blocked(self):
        blockers = self.check("name: release\n")
        self.assert_blocked(blockers, "tag trigger", "uploader is missing", "release-gate")

    def test_release_trigger_must_be_v_tags_only(self):
        for trigger in ("on:\n  push:\n    branches: [master]\n    tags: ['v*']\n", "on:\n  pull_request: {}\n"):
            blockers = self.check(RELEASE.replace("on:\n  push:\n    tags: ['v*']\n", trigger))
            self.assert_blocked(blockers, "tag trigger")

    def test_release_gate_requires_protected_environment(self):
        blockers = self.check(RELEASE.replace("    environment: release\n", ""))
        self.assert_blocked(blockers, "protected 'release' environment")

    def test_release_gate_requires_verifier_invocation(self):
        blockers = self.check(RELEASE.replace(
            "python scripts/release/verify-release-gate.py -RepoRoot . -SkipRefCheck", "echo skipped"))
        self.assert_blocked(blockers, "does not call scripts/release/verify-release-gate.py")

    def test_release_requires_a_pinned_uploader_and_all_assets(self):
        self.assert_blocked(self.check(RELEASE.replace("4b16ca36ffa01f3b44351ceb81325d21f48602d5", "main")), "uploader is missing")
        GATE.blockers.clear()
        self.assert_blocked(self.check(RELEASE.replace("fail_on_unmatched_files: true", "fail_on_unmatched_files: false")), "missing assets")

    def test_release_stages_assets_before_publication(self):
        for old, new, error in (("draft: true", "draft: false", "stage a draft"),
                                ("overwrite_files: false", "overwrite_files: true", "overwriting"),
                                ("--check", "--other", "published tag check"),
                                ("--draft-id", "--other", "draft verification")):
            with self.subTest(old=old):
                GATE.blockers.clear()
                self.assert_blocked(self.check(RELEASE.replace(old, new)), error)

    def test_prerelease_must_bind_to_the_uploader(self):
        blockers = self.check(RELEASE.replace(
            "          prerelease: ${{ contains(github.ref_name, '-') }}\n",
            "      - run: echo decoy\n        with:\n          prerelease: ${{ contains(github.ref_name, '-') }}\n",
        ))
        self.assert_blocked(blockers, "prerelease")

    def test_empty_or_invalid_yaml_is_blocked(self):
        self.assert_blocked(self.check(""), "is empty")
        self.assert_blocked(self.check("name: release\njobs:\n  x:\n    steps:\n      - run: [\n"), "is not valid YAML")

    def test_rc_tag_policy(self):
        GATE.assert_rc_tag_policy("0.6.1-rc.1")
        self.assertEqual(GATE.blockers, [])
        GATE.assert_rc_tag_policy("0.6.1")
        self.assertEqual(GATE.blockers, [])
        for bad in ("0.6", "0.01.0", "0.1.0-rc.01", "1.0.0", "2.0.0-rc.1"):
            GATE.blockers.clear()
            GATE.assert_rc_tag_policy(bad)
            self.assertTrue(any("semver" in blocker for blocker in GATE.blockers), f"expected blocker for {bad}")

    def test_risk_review_gate_requires_release_scoped_approval(self):
        os.environ.pop("RELEASE_RISK_REVIEWED", None)
        self.addCleanup(os.environ.pop, "RELEASE_RISK_REVIEWED", None)
        GATE.assert_risk_review_gate("v0.6.1")
        self.assertTrue(any("RELEASE_RISK_REVIEWED" in blocker for blocker in GATE.blockers))
        GATE.ready.clear()
        GATE.blockers.clear()
        os.environ["RELEASE_RISK_REVIEWED"] = "true"
        GATE.assert_risk_review_gate("v0.6.1")
        self.assertTrue(any("not release-scoped" in blocker for blocker in GATE.blockers))
        GATE.blockers.clear()
        os.environ["RELEASE_RISK_REVIEWED"] = "v0.6.1"
        GATE.assert_risk_review_gate("v0.6.1")
        self.assertEqual(GATE.blockers, [])

    def test_ref_divergence_blocks_behind_release_ref(self):
        def git(repo, *args):
            subprocess.run(["git", "-C", repo, *args], check=True, capture_output=True, text=True)

        with tempfile.TemporaryDirectory(prefix="agenthub-release-refs-") as repo:
            git(repo, "init", "-q")
            git(repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "base")
            git(repo, "branch", "dev")
            git(repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "second")
            git(repo, "branch", "base")
            GATE.assert_release_refs(repo, "base", "dev", False)
        self.assertTrue(any("behind" in blocker for blocker in GATE.blockers))

    def test_ref_divergence_skip_is_explicit(self):
        GATE.assert_release_refs(tempfile.gettempdir(), "base", "dev", True)
        self.assertEqual(GATE.blockers, [])
        self.assertTrue(GATE.warnings)

    def test_independent_workbench_tag_and_collaboration_versions(self):
        files = {path: '{"version": "0.7.1"}' for path in GATE.WORKSPACE_PACKAGE_FILES}
        files["ui/package.json"] = '{"version": "0.1.0-rc.1"}'
        GATE.REPO_ROOT = self.fixture(files)
        GATE.assert_workspace_versions_aligned(GATE.REPO_ROOT, GATE.get_workbench_version(GATE.REPO_ROOT), "v0.1.0-rc.1")
        self.assertEqual(GATE.blockers, [])
        GATE.assert_workspace_versions_aligned(GATE.REPO_ROOT, "0.1.0-rc.1", "v0.7.1")
        self.assert_blocked(GATE.blockers, "does not match workbench version")

        GATE.blockers.clear()
        files["app/web/package.json"] = '{"version": "0.5.0"}'
        GATE.REPO_ROOT = self.fixture(files)
        GATE.assert_workspace_versions_aligned(GATE.REPO_ROOT, "0.1.0-rc.1", "v0.1.0-rc.1")
        self.assert_blocked(GATE.blockers, "app/web/package.json")

    def test_server_release_checks_its_own_stable_tag_manifests_and_approval(self):
        def check(root, tag, approval):
            return subprocess.run(
                [sys.executable, VERIFIER_PATH, "--server", "-RepoRoot", root, "-SkipRefCheck"],
                env=os.environ | {"RELEASE_TAG": tag, "RELEASE_RISK_REVIEWED": approval},
                capture_output=True, text=True, timeout=10,
            )

        files = {path: '{"version": "0.7.2"}' for path in GATE.WORKSPACE_PACKAGE_FILES}
        root = self.fixture(files)
        stable = "server/v0.7.2"
        result = check(root, stable, stable)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        for tag in ("v0.7.2", "v0.1.0-rc.1", "server/v0.7.1", "server/v0.7.2-rc.1", "server/v0.07.2", "server/v1.0.0"):
            with self.subTest(tag=tag):
                self.assertEqual(check(root, tag, tag).returncode, 1)
        for approval in ("", "true", "v0.7.2", "server/v0.7.1"):
            with self.subTest(approval=approval):
                self.assertEqual(check(root, stable, approval).returncode, 1)
        files["app/web/package.json"] = '{"version": "0.7.1"}'
        self.assertEqual(check(self.fixture(files), stable, stable).returncode, 1)

    def bump(self, root, *args):
        return subprocess.run(
            [sys.executable, os.path.join(REPO_ROOT, "scripts", "release", "bump-version.py"), "--repo-root", root, *args],
            capture_output=True, text=True,
        )

    def test_bump_only_updates_workbench_and_rejects_major_versions(self):
        files = {path: '{"version": "0.7.1"}' for path in GATE.WORKSPACE_PACKAGE_FILES}
        files["ui/package.json"] = '{"name": "workbench", "version": "0.1.0-rc.1"}'
        root = self.fixture(files)
        for bad in ("v2", "0.01.0", "0.1.0-rc.01", "1.0.0", "2.0.0-rc.1"):
            self.assertNotEqual(self.bump(root, bad).returncode, 0, bad)
        self.assertEqual(self.bump(root, "--check", "--expected", "0.1.0-rc.1").returncode, 0)
        next_rc = self.bump(root, "0.1.0-rc.2")
        self.assertEqual(next_rc.returncode, 0, next_rc.stderr)
        self.assertEqual(self.bump(root, "--check", "--expected", "0.1.0-rc.2").returncode, 0)
        self.assertNotEqual(self.bump(root, "--check", "--expected", "0.1.0-rc.1").returncode, 0)
        for path in GATE.WORKSPACE_PACKAGE_FILES:
            with open(os.path.join(root, path), encoding="utf-8") as handle:
                self.assertEqual(handle.read(), files[path])

    def test_bump_fails_before_writing_an_invalid_manifest(self):
        root = self.fixture({"ui/package.json": "{bad json"})
        result = self.bump(root, "0.1.0-rc.1")
        self.assertNotEqual(result.returncode, 0)
        with open(os.path.join(root, "ui/package.json"), encoding="utf-8") as handle:
            self.assertEqual(handle.read(), "{bad json")


if __name__ == "__main__":
    unittest.main()
