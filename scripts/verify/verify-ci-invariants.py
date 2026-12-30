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

import yaml

POLICY = {
    "checks.yml": {
        "required_jobs": (
            "validate",
            "go-server",
            "go-daemon",
            "windows-go",
            "windows-frontend",
            "backend-required",
            "frontend-required",
        ),
        "must_always_report": (
            "validate",
            "go-server",
            "go-daemon",
            "windows-go",
            "windows-frontend",
            "backend-required",
            "frontend-required",
        ),
        "exact_check_names": (
            "validate",
            "go-server",
            "go-daemon",
            "windows-go",
            "windows-frontend",
            "backend-required",
            "frontend-required",
        ),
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
                ),
            },
        },
    },
    "release.yml": {
        "required_jobs": ("tag-guard", "release-gate", "release", "server-image"),
        "requires_success": {
            "release-gate": ("tag-guard",),
            "server-image": ("tag-guard", "release-gate", "release"),
        },
        "must_always_report": (),
        "verifier_jobs": {"release-gate": "scripts/release/verify-release-gate.py"},
        "job_scripts": {},
        "required_steps": {},
        "protected_environments": {"release-gate": "release"},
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

    backend = jobs.get("backend-required") or {}
    if "engine-check" not in (backend.get("needs") or []):
        errors.append("checks.yml: backend-required must depend on engine-check")
    for key, expression in (
        ("ENGINE_SELECTED", "${{ needs.changes.outputs.engine }}"),
        ("ENGINE_RESULT", "${{ needs.engine-check.result }}"),
    ):
        if (backend.get("env") or {}).get(key) != expression:
            errors.append(f"checks.yml: backend-required must map {key} to {expression}")


def check_workflow(name, workflow, requirements, errors):
    jobs = workflow.get("jobs") or {}
    if name == "checks.yml":
        check_engine(jobs, errors)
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

    engine = {
        "runs-on": "${{ matrix.os }}",
        "strategy": {"matrix": {"os": ["ubuntu-latest", "windows-latest"]}},
        "steps": [{"run": "bash verify-gosec-gates.sh\nbash run-govulncheck.sh", "if": "runner.os == 'Linux'"}],
    }
    backend = {
        "needs": ["engine-check"],
        "env": {"ENGINE_SELECTED": "${{ needs.changes.outputs.engine }}", "ENGINE_RESULT": "${{ needs.engine-check.result }}"},
    }
    for job, aggregator, expected in (
        (engine, backend, None),
        (None, backend, "missing engine-check"),
        (engine | {"strategy": {"matrix": {"os": ["ubuntu-latest"]}}}, backend, "matrix"),
        (engine | {"runs-on": "windows-latest"}, backend, "matrix"),
        (engine | {"continue-on-error": True}, backend, "advisory"),
        (engine | {"steps": [{"run": "bash run-govulncheck.sh"}]}, backend, "verify-gosec-gates.sh"),
        (engine | {"steps": [{"run": "bash verify-gosec-gates.sh"}]}, backend, "run-govulncheck.sh"),
        (engine, backend | {"needs": ["changes"]}, "depend on engine-check"),
        (engine, backend | {"env": {}}, "ENGINE_SELECTED"),
        (engine, backend | {"env": backend["env"] | {"ENGINE_RESULT": "${{ needs.go-server.result }}"}}, "ENGINE_RESULT"),
    ):
        errors = []
        check_engine({"engine-check": job, "backend-required": aggregator}, errors)
        if (expected is None and errors) or (expected and not any(expected in error for error in errors)):
            raise AssertionError(f"expected {expected!r} for {job}, {aggregator}, got {errors!r}")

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
