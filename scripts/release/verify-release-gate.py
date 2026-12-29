#!/usr/bin/env python3
"""AgentHub release gate verifier.

Verifies release readiness: ref divergence, workflow policy, version alignment,
RC tag policy, and explicit release approvals. It does not tag, push, or upload
releases.

Desktop ships as an unpackaged pure-Go binary (CGO_ENABLED=0), so there is no
installer/signing surface; the gate requires a release-scoped security risk
review only.

Exit 0 when the gate is ready, exit 1 when blockers remain.
"""

import argparse
import json
import os
import re
import subprocess
import sys

import yaml

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
REPO_ROOT = os.path.dirname(os.path.dirname(SCRIPT_DIR))
WORKSPACE_PACKAGE_FILES = (
    "app/package.json",
    "app/desktop-ui/package.json",
    "app/shared/package.json",
    "app/web/package.json",
    "app/workbench/package.json",
)

ready = []
warnings = []
blockers = []


def step(message: str) -> None:
    print(f"\n>>> {message}", flush=True)


def ready_check(message: str) -> None:
    print(f"READY: {message}", flush=True)
    ready.append(message)


def blocker(message: str) -> None:
    print(f"BLOCKER: {message}", flush=True)
    blockers.append(message)


def warn(message: str) -> None:
    print(f"WARN: {message}", flush=True)
    warnings.append(message)


def read_text(relative_path: str) -> str:
    full_path = os.path.join(REPO_ROOT, relative_path.replace("/", os.sep))
    if not os.path.isfile(full_path):
        blocker(f"required file is missing: {relative_path}")
        return ""
    with open(full_path, encoding="utf-8", errors="replace") as handle:
        return handle.read()


def read_json(relative_path: str) -> object:
    full_path = os.path.join(REPO_ROOT, relative_path.replace("/", os.sep))
    with open(full_path, encoding="utf-8", errors="replace") as handle:
        return json.loads(handle.read())


def invoke_git(repo_root: str, arguments: list) -> tuple:
    run = subprocess.run(
        ["git", "-C", repo_root, *arguments],
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
        encoding="utf-8",
        errors="replace",
    )
    return run.returncode, run.stdout.splitlines()


def assert_release_refs(repo_root: str, base_ref: str, dev_ref: str, skip_ref_check: bool) -> None:
    if skip_ref_check:
        warn("ref check skipped by caller")
        return

    step("release refs")
    for ref in (base_ref, dev_ref):
        probe_exit, probe_output = invoke_git(repo_root, ["rev-parse", "--verify", ref])
        if probe_exit != 0:
            blocker(f"required ref is unavailable: {ref}")
            return
        ready_check(f"{ref} resolves to {probe_output[0] if probe_output else ''}")

    behind_exit, behind_output = invoke_git(repo_root, ["rev-list", "--count", f"{dev_ref}..{base_ref}"])
    ahead_exit, ahead_output = invoke_git(repo_root, ["rev-list", "--count", f"{base_ref}..{dev_ref}"])
    if behind_exit != 0 or ahead_exit != 0:
        blocker(f"could not compute {dev_ref} divergence from {base_ref}")
        return

    behind_count = int(behind_output[0]) if behind_output and behind_output[0].isdigit() else 0
    ahead_count = int(ahead_output[0]) if ahead_output and ahead_output[0].isdigit() else 0
    if behind_count > 0:
        blocker(f"{dev_ref} is behind {base_ref} by {behind_count} commit(s); rebase or merge before releasing")
    else:
        ready_check(f"{dev_ref} is not behind {base_ref}")
    ready_check(f"{dev_ref} is ahead of {base_ref} by {ahead_count} commit(s)")


def load_workflow(relative_path: str):
    text = read_text(relative_path)
    full_path = os.path.join(REPO_ROOT, relative_path.replace("/", os.sep))
    if not os.path.isfile(full_path):
        return None
    if not text.strip():
        blocker(f"{relative_path} is empty - cannot verify its policy")
        return None
    try:
        workflow = yaml.safe_load(text)
    except yaml.YAMLError as exc:
        blocker(f"{relative_path} is not valid YAML: {exc}")
        return None
    if not isinstance(workflow, dict):
        blocker(f"{relative_path} does not parse to a workflow mapping")
        return None
    return workflow


def workflow_triggers(workflow) -> dict:
    triggers = workflow.get("on", workflow.get(True))
    return triggers if isinstance(triggers, dict) else {}


def advisory(item) -> bool:
    value = item.get("continue-on-error")
    if value is None:
        return False
    return str(value).strip().lower() not in {"false", "${{ false }}", "0", "none", ""}


def disabled(item) -> bool:
    return advisory(item) or str(item.get("if", "")).strip().lower() in {"false", "${{ false }}"}


def steps(job) -> list:
    return [step for step in job.get("steps") or [] if isinstance(step, dict) and not disabled(step)]


def step_invokes(step, script: str, *required_args: str) -> bool:
    for raw in str(step.get("run") or "").splitlines():
        line = raw.split("#", 1)[0].strip()
        if not line or line.startswith(("echo ", "printf ", "cat ", "test ", "which ")):
            continue
        if script in line and all(argument in line for argument in required_args):
            return True
    return False


def assert_workflow_policy(repo_root: str) -> None:
    step("release workflow policy")
    release = load_workflow(".github/workflows/release.yml")

    if release is None:
        return

    triggers = workflow_triggers(release)
    push = triggers.get("push")
    tag_triggered = (
        set(triggers) == {"push"}
        and isinstance(push, dict)
        and set(push) == {"tags"}
        and push.get("tags") == ["v*"]
    )
    (ready_check if tag_triggered else blocker)(
        "release workflow is tag-triggered on v* only"
        if tag_triggered
        else "release workflow tag trigger is missing or not constrained to v*"
    )

    jobs = release.get("jobs") or {}
    release_gate = jobs.get("release-gate")
    if not isinstance(release_gate, dict):
        blocker("release workflow is missing the protected release-gate job")
    elif str(release_gate.get("environment", "")) != "release":
        blocker("release-gate job must run in the protected 'release' environment")
    else:
        gate_steps = steps(release_gate)
        if not any(step_invokes(candidate, "scripts/release/verify-release-gate.py") for candidate in gate_steps):
            blocker("release-gate job does not call scripts/release/verify-release-gate.py")
        else:
            ready_check("release-gate job runs in protected environment and invokes the release gate verifier")

    release_job = jobs.get("release")
    uploader = None
    if isinstance(release_job, dict):
        uploader = next(
            (
                candidate
                for candidate in steps(release_job)
                if str(candidate.get("uses", "")).startswith("softprops/action-gh-release@v3")
            ),
            None,
        )
    if uploader is None:
        blocker("release workflow GitHub Release uploader is missing")
    else:
        ready_check("release workflow has the real GitHub Release uploader in the release job")
        prerelease = str((uploader.get("with") or {}).get("prerelease", "")).strip()
        if re.fullmatch(r"\$\{\{\s*contains\(\s*github\.ref_name\s*,\s*'-'\s*\)\s*\}\}", prerelease):
            ready_check("RC tags become GitHub prereleases via contains(github.ref_name, '-')")
        else:
            blocker("release workflow prerelease policy is not tied to hyphenated semver tags")


def get_desktop_version(repo_root: str) -> str:
    package_json = read_json("app/desktop-ui/package.json")
    package_version = str(package_json["version"])
    ready_check(f"desktop package version is {package_version}")
    return package_version


def assert_workspace_versions_aligned(repo_root: str, expected_version: str, release_tag: str = "") -> None:
    step("workspace version alignment")
    mismatches = []
    for relative in WORKSPACE_PACKAGE_FILES:
        full_path = os.path.join(repo_root, relative.replace("/", os.sep))
        if not os.path.isfile(full_path):
            blocker(f"required workspace package manifest is missing: {relative}")
            continue
        package_json = read_json(relative)
        package_version = str(package_json.get("version", "")).strip()
        if package_version != expected_version:
            mismatches.append(f"{relative}={package_version!r}")
    if mismatches:
        blocker(
            f"workspace package versions drift from desktop version {expected_version}: {', '.join(mismatches)}; "
            f"run python scripts/release/bump-version.py {expected_version}"
        )
    else:
        ready_check(f"all {len(WORKSPACE_PACKAGE_FILES)} app workspace packages are aligned at {expected_version}")

    tag = (release_tag or os.environ.get("RELEASE_TAG", "")).strip()
    if tag and tag != f"v{expected_version}":
        blocker(f"release tag {tag} does not match workspace version v{expected_version}")


def assert_rc_tag_policy(version: str) -> None:
    step("RC and tag policy")
    if re.fullmatch(r"(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)-rc\.(0|[1-9]\d*)", version):
        ready_check(f"current desktop version is an RC semver: {version}")
        ready_check(f"next RC tag convention: v{version}")
    elif re.fullmatch(r"(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)", version):
        warn(f"current desktop version is stable semver: {version}; use only after release blockers are closed")
    else:
        blocker(f"desktop version is not an accepted stable or rc semver: {version}")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("-RepoRoot", "--RepoRoot", default=".", help="repository root")
    parser.add_argument("-BaseRef", "--BaseRef", default="origin/master", help="base (master) git ref")
    parser.add_argument("-DevRef", "--DevRef", default="HEAD", help="release candidate git ref")
    parser.add_argument("-ReportPath", "--ReportPath", default=".tmp/release-gate-report.json", help="release gate report output path")
    parser.add_argument("-SkipRefCheck", "--SkipRefCheck", action="store_true", help="skip the git ref divergence check")
    parser.add_argument("-ReleaseTag", "--ReleaseTag", default="", help="release tag the risk review must name (default: RELEASE_TAG)")
    args = parser.parse_args()

    global REPO_ROOT
    REPO_ROOT = os.path.abspath(args.RepoRoot)

    assert_release_refs(REPO_ROOT, args.BaseRef, args.DevRef, args.SkipRefCheck)
    assert_workflow_policy(REPO_ROOT)
    version = get_desktop_version(REPO_ROOT)
    assert_workspace_versions_aligned(REPO_ROOT, version, args.ReleaseTag)
    assert_rc_tag_policy(version)

    step("blocking external approvals")
    assert_risk_review_gate(args.ReleaseTag)

    report_full_path = os.path.normpath(args.ReportPath if os.path.isabs(args.ReportPath) else os.path.join(REPO_ROOT, args.ReportPath))
    os.makedirs(os.path.dirname(report_full_path), exist_ok=True)
    report = {
        "mode": "agenthub-release-gate",
        "baseRef": args.BaseRef,
        "releaseRef": args.DevRef,
        "desktopVersion": version,
        "ready": ready,
        "warnings": warnings,
        "blockers": blockers,
    }
    with open(report_full_path, "w", encoding="utf-8") as handle:
        json.dump(report, handle, indent=2, ensure_ascii=False)

    print(f"\nRelease gate report: {report_full_path}", flush=True)
    if blockers:
        print(f"Release gate BLOCKED with {len(blockers)} blocker(s).", flush=True)
        return 1
    print("Release gate READY.", flush=True)
    return 0


def assert_risk_review_gate(release_tag: str = "") -> None:
    step("security risk review")
    tag = (release_tag or os.environ.get("RELEASE_TAG", "")).strip()
    reviewed = os.environ.get("RELEASE_RISK_REVIEWED", "").strip()
    if not tag:
        blocker("release tag is required to scope the security risk review (set RELEASE_TAG)")
    elif reviewed == tag:
        ready_check(f"security risk review recorded for {tag}")
    elif reviewed.lower() == "true":
        blocker("RELEASE_RISK_REVIEWED=true is not release-scoped; set it to the release tag")
    else:
        blocker(f"security risk review not recorded for {tag}; set RELEASE_RISK_REVIEWED={tag} after maintainer review")


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as exc:  # noqa: BLE001
        print(f"ERROR: {exc}", file=sys.stderr, flush=True)
        sys.exit(1)
