#!/usr/bin/env python3
"""Assert the CI workflow keeps its security and contract gates wired.

This is a structural policy check, not a workflow interpreter. actionlint owns
workflow syntax and shell parsing; this script only verifies that required
jobs/steps still exist, cannot become advisory, and keep their script wiring.
"""

import argparse
import os
import re
import sys
from pathlib import Path

import yaml

# GitHub branch protection uses these exact, always-reported names.
REQUIRED_CHECKS = (
    "validate", "go-server", "go-daemon", "windows-go", "windows-frontend",
    "backend-required", "frontend-required",
)

POLICY = {
    "checks.yml": {
        "required_jobs": REQUIRED_CHECKS,
        "must_always_report": REQUIRED_CHECKS,
        "exact_check_names": REQUIRED_CHECKS,
        "verifier_jobs": {
            "vuln-scan-js": "verify-vulnerability-gates.sh",
            "vuln-scan-go": "verify-vulnerability-gates.sh",
        },
        "job_scripts": {
            "validate": (
                "scripts/verify/verify-doc-ssot.py",
                "scripts/verify/verify-openapi-contract.py",
                "scripts/verify/verify-shared-rest-contract.py",
                "scripts/verify/verify-oidc-code-ssot.py",
                "scripts/verify/verify-outbound-client-hygiene.py",
                "scripts/verify/verify-commit-messages.sh",
            ),
            "go-server": ("scripts/verify/verify-gosec-gates.sh", "scripts/verify/run-govulncheck.sh"),
            "go-daemon": ("scripts/verify/verify-gosec-gates.sh", "scripts/verify/run-govulncheck.sh"),
        },
        "required_steps": {
            "validate": {
                "Secret guard": ("check-secrets.sh",),
                "Lint Python gates (ruff)": ("ruff check",),
                "Self-test security and contract gates": (
                    "test_verify_vulnerability_gates.sh",
                    "test_verify_gosec_gates.sh",
                    "test_check_secrets.sh",
                    "verify-doc-ssot.py --self-test",
                    "verify-ci-invariants.py --self-test",
                    "test_engine_aggregation.py",
                    "bump-version.py",
                    "test_verify_release_gate.py",
                    "test_package_workbench.py",
                    "test_publish_workbench.py",
                ),
            },
        },
    },
    "release.yml": {
        "required_jobs": ("tag-guard", "release-gate", "build-workbench", "release"),
        "requires_success": {
            "release-gate": ("tag-guard",),
            "build-workbench": ("tag-guard", "release-gate"),
            "release": ("tag-guard", "release-gate", "build-workbench"),
        },
        "must_always_report": (),
        "verifier_jobs": {
            "tag-guard": "scripts/release/bump-version.py",
            "release-gate": "scripts/release/verify-release-gate.py",
            "build-workbench": "scripts/release/package-workbench.py",
        },
        "job_scripts": {},
        "required_steps": {},
        "protected_environments": {"release-gate": "release"},
    },
    "release-server.yml": {
        "required_jobs": ("server-gate", "server-image"),
        "requires_success": {"server-image": ("server-gate",)},
        "verifier_jobs": {"server-gate": "scripts/release/verify-release-gate.py --server"},
        "protected_environments": {"server-gate": "release"},
    },
    "cd-pr-check.yml": {
        "required_jobs": ("deployment-files", "docker-build-dry"),
        "must_always_report": (),
        "verifier_jobs": {},
        "job_scripts": {"deployment-files": ("scripts/verify/verify-deployment-shape.py",)},
        "required_steps": {},
    },
}

SCRIPT_REFERENCE = re.compile(r"(?:^|[\s\"'])((?:\./)?scripts/[A-Za-z0-9_./-]+\.(?:py|sh))")


def job_steps(job):
    return [step for step in job.get("steps") or [] if isinstance(step, dict)]


def advisory(item):
    value = item.get("continue-on-error")
    if value is None:
        return False
    return str(value).strip().lower() not in {"false", "${{ false }}", "0", "none", ""}


def command_invokes(step, command):
    pattern = re.compile(rf"(?<![\w.-]){re.escape(command)}(?![\w.-])")
    for raw in str(step.get("run") or "").splitlines():
        line = raw.split("#", 1)[0]
        if pattern.search(line):
            return True
    return False


def step_named(job, name):
    return next((step for step in job_steps(job) if str(step.get("name", "")) == name), None)


def check_engine(jobs, errors):
    engine = jobs.get("engine-check")
    if not isinstance(engine, dict):
        errors.append("checks.yml: missing engine-check")
        return
    matrix = (engine.get("strategy") or {}).get("matrix") or {}
    if engine.get("runs-on") != "${{ matrix.os }}" or not {"ubuntu-latest", "windows-latest"}.issubset(matrix.get("os") or []):
        errors.append("checks.yml: engine-check must run the Linux and Windows matrix")
    steps = job_steps(engine)
    if advisory(engine) or any(advisory(step) for step in steps):
        errors.append("checks.yml: engine-check cannot be advisory")
    for script in ("verify-gosec-gates.sh", "run-govulncheck.sh"):
        if not any(command_invokes(step, script) and step.get("if") in (None, "runner.os == 'Linux'") for step in steps):
            errors.append(f"checks.yml: engine-check does not run {script} on Linux")
    if not any(command_invokes(step, "go -C shell test") and step.get("if") in (None, "runner.os == 'Windows'") for step in steps):
        errors.append("checks.yml: engine-check must keep native Windows shell tests")


def check_aggregators(jobs, errors):
    outputs = (jobs.get("changes") or {}).get("outputs") or {}
    for name, legacy, lane, results in (
        ("backend-required", "go", "engine", {
            "DAEMON_RESULT": "go-daemon", "SERVER_RESULT": "go-server", "INTEGRATION_RESULT": "backend-integration",
        }),
        ("frontend-required", "frontend", "ui", {"CHECK_RESULT": "frontend-check"}),
    ):
        job = jobs.get(name) or {}
        steps = job_steps(job)
        if job.get("if") != "always()" or not steps or any(advisory(step) or "if" in step for step in steps):
            errors.append(f"checks.yml: {name} must always evaluate its gates without advisory steps")
        for output in (legacy, lane):
            if outputs.get(output) != "${{ steps.filter.outputs.%s }}" % output:
                errors.append(f"checks.yml: changes must forward the {output} filter")
        results = results | {f"{lane.upper()}_RESULT": f"{lane}-check"}
        for dependency in ("changes", *results.values()):
            if dependency not in (job.get("needs") or []):
                errors.append(f"checks.yml: {name} must depend on {dependency}")
        bindings = {
            "EVENT_NAME": "${{ github.event_name }}",
            "CHANGES_STATUS": "${{ needs.changes.result }}",
            "CHANGE_RESULT": "${{ needs.changes.outputs.%s }}" % legacy,
            f"{lane.upper()}_SELECTED": "${{ needs.changes.outputs.%s }}" % lane,
            **{key: "${{ needs.%s.result }}" % dep for key, dep in results.items()},
        }
        for key, expression in bindings.items():
            if (job.get("env") or {}).get(key) != expression:
                errors.append(f"checks.yml: {name} must map {key} to {expression}")


def check_ui(jobs, errors):
    changes = job_steps(jobs.get("changes") or {})
    path_filter = next((step for step in changes if step.get("id") == "filter"), {})
    filters = yaml.safe_load((path_filter.get("with") or {}).get("filters") or "{}")
    for pattern in (
        "ui/**", "engine/**", "shell/**", "pkg/**", "go.work*", "daemon/go.*", "desktop/go.*",
        "server/go.*", "Makefile", ".github/workflows/checks.yml",
    ):
        if pattern not in (filters.get("ui") or []):
            errors.append(f"checks.yml: ui filter must cover {pattern}")

    if ".github/actions/setup-node-pnpm/**" not in (filters.get("frontend") or []):
        errors.append("checks.yml: frontend filter must include its setup action")
    job = jobs.get("ui-check") or {}
    condition = "github.event_name == 'workflow_dispatch' || needs.changes.outputs.ui == 'true'"
    if job.get("needs") != "changes" or job.get("if") != condition:
        errors.append("checks.yml: ui-check must run on UI changes and dispatch")
    steps = job_steps(job)
    if advisory(job) or any(advisory(step) or "if" in step for step in steps):
        errors.append("checks.yml: ui-check steps cannot be skipped or made advisory")
    checkouts = [step for step in steps if step.get("uses", "").startswith("actions/checkout@")]
    build = next((step for step in steps if command_invokes(step, "make build-engine-ui")), None)
    if len(checkouts) != 1 or not build or steps.index(checkouts[0]) > steps.index(build):
        errors.append("checks.yml: ui-check must install, build and verify in one checkout")
        return
    defaults = (job.get("defaults") or {}).get("run") or {}
    directory = build.get("working-directory", defaults.get("working-directory"))
    if directory not in (None, ".") or (build.get("env") or {}).get("CGO_ENABLED") != "0":
        errors.append("checks.yml: ui-check must build from the repository root with CGO_ENABLED=0")

    # The Windows shell must consume the bundle just verified by the Go test.
    lines = (line.strip() for line in build["run"].splitlines())
    for command in (
        "make build-engine-ui", "GOOS=windows GOARCH=amd64 go -C shell build",
    ):
        if not any((line == command or line.startswith(command + " ")) and "||" not in line for line in lines):
            errors.append(f"checks.yml: ui-check missing or out of order: {command}")
            break


def check_workflow(name, workflow, requirements, errors):
    jobs = workflow.get("jobs") or {}
    if name == "checks.yml":
        check_engine(jobs, errors)
        check_aggregators(jobs, errors)
        check_ui(jobs, errors)
    for job_name in requirements["required_jobs"]:
        if not isinstance(jobs.get(job_name), dict):
            errors.append(f"{name}: required job '{job_name}' is missing")

    for job_name in requirements.get("exact_check_names", ()):
        job = jobs.get(job_name)
        if not isinstance(job, dict):
            continue
        reported_name = str(job.get("name") or job_name).strip()
        if reported_name != job_name:
            errors.append(
                f"{name}: required job '{job_name}' overrides check name to '{reported_name}' "
                f"(must report exact context '{job_name}')"
            )

    for job_name in requirements.get("must_always_report", ()):
        job = jobs.get(job_name)
        if not isinstance(job, dict):
            continue
        if advisory(job):
            errors.append(f"{name}: required job '{job_name}' is warning-only")
        condition = str(job.get("if", ""))
        if condition and "always()" not in condition and "!cancelled()" not in condition:
            errors.append(f"{name}: required job '{job_name}' can be skipped by its condition")

    for job_name, script in requirements.get("verifier_jobs", {}).items():
        job = jobs.get(job_name)
        if not isinstance(job, dict):
            errors.append(f"{name}: missing verifier job {job_name}")
            continue
        matching = [step for step in job_steps(job) if command_invokes(step, script)]
        if not matching:
            errors.append(f"{name}: job '{job_name}' does not run {script}")
        for step in matching:
            if advisory(step) or step.get("if"):
                errors.append(f"{name}: {script} in '{job_name}' can be skipped or made advisory")

    for job_name, scripts in requirements.get("job_scripts", {}).items():
        job = jobs.get(job_name)
        if not isinstance(job, dict):
            continue
        for script in scripts:
            matching = [step for step in job_steps(job) if command_invokes(step, script)]
            if not matching:
                errors.append(f"{name}: job '{job_name}' does not run {script}")
            for step in matching:
                if advisory(step):
                    errors.append(f"{name}: {script} in '{job_name}' is advisory")

    for job_name, required_steps in requirements.get("required_steps", {}).items():
        job = jobs.get(job_name)
        if not isinstance(job, dict):
            continue
        for step_name, commands in required_steps.items():
            step = step_named(job, step_name)
            if step is None:
                errors.append(f"{name}: job '{job_name}' is missing required step '{step_name}'")
                continue
            if advisory(step) or step.get("if"):
                errors.append(f"{name}: required step '{step_name}' in '{job_name}' can be skipped or made advisory")
            for command in commands:
                if not command_invokes(step, command):
                    errors.append(
                        f"{name}: required step '{step_name}' in '{job_name}' does not run {command}"
                    )

    for job_name, environment in requirements.get("protected_environments", {}).items():
        job = jobs.get(job_name)
        if isinstance(job, dict) and str(job.get("environment", "")) != environment:
            errors.append(f"{name}: job '{job_name}' must run in the protected '{environment}' environment")

    for job_name, gates in requirements.get("requires_success", {}).items():
        job = jobs.get(job_name) or {}
        needs = job.get("needs") or []
        if isinstance(needs, str):
            needs = [needs]
        # Keep GitHub's default success() condition, including skipped dependencies.
        if "if" in job:
            errors.append(f"{name}: job '{job_name}' must use the default success condition")
        for gate in gates:
            if gate not in needs or advisory(jobs.get(gate) or {}):
                errors.append(f"{name}: job '{job_name}' must require success of '{gate}'")


def check_script_references(name, workflow, repo_root, errors):
    for job in (workflow.get("jobs") or {}).values():
        if not isinstance(job, dict):
            continue
        for step in job_steps(job):
            for match in SCRIPT_REFERENCE.finditer(str(step.get("run") or "")):
                relative = match.group(1).lstrip("./")
                if not os.path.isfile(os.path.join(repo_root, relative)):
                    errors.append(
                        f"{name}: step '{step.get('name', '<unnamed>')}' references missing {relative}"
                    )


def verify(repo_root, checks_path, release_path, cd_pr_path):
    errors = []
    paths = {
        "checks.yml": checks_path,
        "release.yml": release_path,
        "release-server.yml": os.path.join(repo_root, ".github/workflows/release-server.yml"),
        "cd-pr-check.yml": cd_pr_path,
    }
    for name, path in paths.items():
        with open(path, encoding="utf-8") as handle:
            workflow = yaml.safe_load(handle)
        check_workflow(name, workflow, POLICY[name], errors)
        check_script_references(name, workflow, repo_root, errors)
    return errors


def run_self_test():
    requirements = {
        "required_jobs": ("validate",),
        "must_always_report": ("validate",),
        "exact_check_names": ("validate",),
        "verifier_jobs": {},
        "job_scripts": {"validate": ("gate.py",)},
        "required_steps": {"validate": {"Secret guard": ("gate.py",)}},
        "protected_environments": {},
    }

    def workflow(*, run="python gate.py", step_extra=None, job_extra=None):
        step = {"name": "Secret guard", "run": run}
        step.update(step_extra or {})
        job = {"steps": [step]}
        job.update(job_extra or {})
        return {"jobs": {"validate": job}}

    cases = {
        "valid": (workflow(), None),
        "missing-job": ({"jobs": {}}, "required job 'validate' is missing"),
        "advisory-step": (workflow(step_extra={"continue-on-error": True}), "advisory"),
        "missing-script": (workflow(run="echo no gate"), "does not run gate.py"),
        "conditional-step": (workflow(step_extra={"if": "${{ false }}"}), "can be skipped"),
        "skippable-required-job": (workflow(job_extra={"if": "false"}), "can be skipped"),
        "renamed-required-job": (workflow(job_extra={"name": "Validate repo"}), "must report exact context 'validate'"),
    }
    for label, (fixture, expected) in cases.items():
        errors = []
        check_workflow("fixture.yml", fixture, requirements, errors)
        message = "; ".join(errors)
        if expected and expected not in message:
            raise AssertionError(f"{label}: expected {expected!r}, got {message!r}")
        if not expected and errors:
            raise AssertionError(f"{label}: expected no errors, got {message!r}")

    protected = {
        "required_jobs": ("release-gate",),
        "must_always_report": (),
        "verifier_jobs": {"release-gate": "scripts/release/verify-release-gate.py"},
        "job_scripts": {},
        "required_steps": {},
        "protected_environments": {"release-gate": "release"},
    }
    env_cases = {
        "protected-valid": ({"jobs": {"release-gate": {"environment": "release", "steps": [{"run": "python scripts/release/verify-release-gate.py"}]}}}, None),
        "protected-missing": ({"jobs": {"release-gate": {"steps": [{"run": "python scripts/release/verify-release-gate.py"}]}}}, "protected 'release' environment"),
        "protected-verifier-skipped": ({"jobs": {"release-gate": {"environment": "release", "steps": [{"if": "false", "run": "python scripts/release/verify-release-gate.py"}]}}}, "can be skipped or made advisory"),
    }
    for label, (fixture, expected) in env_cases.items():
        errors = []
        check_workflow("fixture.yml", fixture, protected, errors)
        message = "; ".join(errors)
        if expected and expected not in message:
            raise AssertionError(f"{label}: expected {expected!r}, got {message!r}")
        if not expected and errors:
            raise AssertionError(f"{label}: expected no errors, got {message!r}")

    for image, gate, expected in (
        ({"needs": "gate"}, {}, None),
        ({"needs": ["build", "gate"]}, {}, None),
        ({"needs": "build"}, {}, "must require success"),
        ({"needs": "gate"}, {"continue-on-error": True}, "must require success"),
        ({"needs": "gate", "if": "always()"}, {}, "default success condition"),
    ):
        errors = []
        check_workflow(
            "fixture.yml",
            {"jobs": {"gate": gate, "image": image}},
            {"required_jobs": ("image", "gate"), "requires_success": {"image": ("gate",)}},
            errors,
        )
        if (expected is None and errors) or (expected and not any(expected in error for error in errors)):
            raise AssertionError(f"expected {expected!r} for {image}, {gate}, got {errors!r}")

    # Mutate the actual wiring so the positive fixture follows the checked-in workflow.
    checks = Path(__file__).resolve().parents[2] / ".github/workflows/checks.yml"
    jobs = yaml.safe_load(checks.read_text(encoding="utf-8"))["jobs"]

    def check_case(name, patch, expected):
        job = jobs[name] | patch if patch is not None else None
        errors = []
        check_workflow("checks.yml", {"jobs": jobs | {name: job}}, POLICY["checks.yml"], errors)
        if (expected is None and errors) or (expected and not any(expected in error for error in errors)):
            raise AssertionError(f"expected {expected!r} for {name}, got {errors!r}")

    check_case("engine-check", {}, None)
    check_case("vuln-scan-js", None, "missing verifier job vuln-scan-js")
    check_case("vuln-scan-go", None, "missing verifier job vuln-scan-go")
    check_case("engine-check", None, "missing engine-check")
    check_case("engine-check", {"strategy": {"matrix": {"os": ["ubuntu-latest"]}}}, "matrix")
    check_case("engine-check", {"runs-on": "windows-latest"}, "matrix")
    check_case("engine-check", {"continue-on-error": True}, "advisory")
    check_case("engine-check", {"steps": [{"run": "bash run-govulncheck.sh"}]}, "verify-gosec-gates.sh")
    check_case("engine-check", {"steps": [{"run": "bash verify-gosec-gates.sh"}]}, "run-govulncheck.sh")
    check_case("engine-check", {"steps": []}, "native Windows shell tests")
    for name, lane in (("backend-required", "engine"), ("frontend-required", "ui")):
        check_case(name, {"needs": ["changes"]}, f"depend on {lane}-check")
        for key in ("CHANGE_RESULT", f"{lane.upper()}_SELECTED", f"{lane.upper()}_RESULT"):
            check_case(name, {"env": jobs[name]["env"] | {key: "${{ needs.changes.result }}"}}, key)
        check_case(name, {"steps": [{"if": "false", "run": "true"}]}, "must always evaluate")
    check_case("changes", {"outputs": {}}, "forward the ui filter")
    check_case("changes", {"steps": [{"id": "filter", "with": {"filters": "ui: ['ui/**']"}}]}, "cover shell/**")
    check_case("ui-check", {"if": "false"}, "must run on UI changes")
    check_case("ui-check", {"continue-on-error": True}, "advisory")
    steps = jobs["ui-check"]["steps"]
    build = next(step for step in steps if command_invokes(step, "make build-engine-ui"))
    check_case("ui-check", {"steps": [build]}, "one checkout")
    for patch, expected in (
        ({"if": False}, "skipped"),
        ({"env": {"CGO_ENABLED": "1"}}, "CGO_ENABLED=0"),
        ({"run": build["run"].replace("make build-engine-ui", "make build-engine")}, "one checkout"),
        ({"run": build["run"].replace("GOOS=windows", "")}, "GOOS=windows"),
        ({"run": "\n".join(reversed(build["run"].splitlines()))}, "out of order"),
    ):
        check_case("ui-check", {"steps": [step | patch if step is build else step for step in steps]}, expected)

    print("CI invariant self-test ok")


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--checks", default=".github/workflows/checks.yml")
    parser.add_argument("--release", default=".github/workflows/release.yml")
    parser.add_argument("--cd-pr", default=".github/workflows/cd-pr-check.yml")
    parser.add_argument("--self-test", action="store_true")
    args = parser.parse_args()
    if args.self_test:
        run_self_test()
        return 0
    errors = verify(os.getcwd(), args.checks, args.release, args.cd_pr)
    if errors:
        for error in errors:
            print(f"FAIL: {error}", file=sys.stderr)
        return 1
    print("CI invariant check ok")
    return 0


if __name__ == "__main__":
    sys.exit(main())
