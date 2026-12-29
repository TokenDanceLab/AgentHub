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
      - uses: softprops/action-gh-release@v3
        with:
          tag_name: ${{ github.ref_name }}
          prerelease: ${{ contains(github.ref_name, '-') }}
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
        for bad in ("0.6", "0.08.0", "0.8.0-rc.01"):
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

    def test_workspace_version_alignment_blocks_drift_and_tag_mismatch(self):
        aligned_files = {
            path: '{"name": "pkg", "version": "0.7.1"}\n' for path in GATE.WORKSPACE_PACKAGE_FILES
        }
        GATE.REPO_ROOT = self.fixture(aligned_files)
        GATE.assert_workspace_versions_aligned(GATE.REPO_ROOT, "0.7.1", "v0.7.1")
        self.assertEqual(GATE.blockers, [])

        GATE.blockers.clear()
        GATE.assert_workspace_versions_aligned(GATE.REPO_ROOT, "0.7.1", "v0.8.0")
        self.assert_blocked(GATE.blockers, "does not match workspace version")

        drifted_files = dict(aligned_files)
        drifted_files["app/web/package.json"] = '{"name": "@agenthub/web", "version": "0.5.0"}\n'
        GATE.blockers.clear()
        GATE.REPO_ROOT = self.fixture(drifted_files)
        GATE.assert_workspace_versions_aligned(GATE.REPO_ROOT, "0.7.1", "v0.7.1")
        self.assert_blocked(GATE.blockers, "app/web/package.json")

    def test_bump_version_script_syncs_and_rejects_invalid_semver(self):
        bump_script = os.path.join(REPO_ROOT, "scripts", "release", "bump-version.py")
        root = self.fixture(
            {
                "app/package.json": '{"name": "root", "version": "0.5.0"}\n',
                "app/desktop-ui/package.json": '{"name": "desktop", "version": "0.7.1"}\n',
                "app/shared/package.json": '{"name": "shared", "version": "0.5.0"}\n',
                "app/web/package.json": '{"name": "web", "version": "0.5.0"}\n',
                "app/workbench/package.json": '{"name": "workbench", "version": "0.5.0"}\n',
            }
        )
        drifted = subprocess.run(
            [sys.executable, bump_script, "--repo-root", root, "--check"],
            capture_output=True,
            text=True,
        )
        self.assertNotEqual(drifted.returncode, 0)

        for bad in ("v2", "0.08.0", "0.8.0-rc.01"):
            invalid = subprocess.run(
                [sys.executable, bump_script, "--repo-root", root, bad],
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(invalid.returncode, 0, f"expected failure for {bad}")

        bumped = subprocess.run(
            [sys.executable, bump_script, "--repo-root", root, "0.8.0-rc.1"],
            capture_output=True,
            text=True,
        )
        self.assertEqual(bumped.returncode, 0, bumped.stderr)

        checked = subprocess.run(
            [sys.executable, bump_script, "--repo-root", root, "--check", "--expected", "0.8.0-rc.1"],
            capture_output=True,
            text=True,
        )
        self.assertEqual(checked.returncode, 0, checked.stderr)

    def test_bump_version_preflights_all_manifests_before_writing(self):
        bump_script = os.path.join(REPO_ROOT, "scripts", "release", "bump-version.py")
        root = self.fixture(
            {
                "app/package.json": '{"name": "root", "version": "0.7.1"}\n',
                "app/desktop-ui/package.json": '{"name": "desktop", "version": "0.7.1"}\n',
                "app/shared/package.json": '{"name": "shared", "version": "0.7.1"}\n',
                "app/web/package.json": '{"name": "web", "version": "0.7.1"}\n',
                "app/workbench/package.json": "{not-valid-json\n",
            }
        )
        result = subprocess.run(
            [sys.executable, bump_script, "--repo-root", root, "0.8.0"],
            capture_output=True,
            text=True,
        )
        self.assertNotEqual(result.returncode, 0)
        with open(os.path.join(root, "app", "package.json"), encoding="utf-8") as handle:
            self.assertIn('"0.7.1"', handle.read())


if __name__ == "__main__":
    unittest.main()
