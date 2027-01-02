#!/usr/bin/env python3
"""Run reverse verification on a throwaway copy of the Go modules.

Usage: reverse-check.py <mutations.json> [--repo <root>] [--timeout 60] [--memlimit 2GiB]

mutations.json is a list of objects with these keys:

    name     label for the report
    file     repository-relative source file to mutate
    find     exact text that must occur exactly once in that file
    replace  text that replaces it
    package  Go package pattern to test (default "./internal/harness/")
    tests    -run pattern for the tests that must fail

Every mutation is applied to a temporary copy, never to the working tree, and
only one mutation is live at a time. Each run is bounded by the Go test
timeout, an outer wall-clock backstop that kills the whole process tree, and a
Go memory limit. A mutation counts as killed only when the tests fail on their
own; a timeout, a build failure or a passing run is reported separately and
makes the script exit non-zero.
"""

import argparse
import json
import os
import shutil
import signal
import subprocess
import sys
import tempfile
from pathlib import Path

MODULES = ("engine", "pkg")
SKIP = shutil.ignore_patterns(".git", "node_modules", "dist", ".worktrees")
REPORTED_OUTPUT_CHARS = 4000


def parse_args():
    parser = argparse.ArgumentParser(description="Bounded reverse verification on a temporary copy.")
    parser.add_argument("mutations", type=Path, help="JSON file with the mutation list")
    parser.add_argument("--repo", type=Path, default=Path(__file__).resolve().parents[2])
    parser.add_argument("--timeout", type=int, default=60, help="seconds per mutation run")
    parser.add_argument("--memlimit", default="2GiB", help="GOMEMLIMIT for the test process")
    return parser.parse_args()


def kill_tree(proc):
    if os.name == "nt":
        subprocess.run(["taskkill", "/T", "/F", "/PID", str(proc.pid)], capture_output=True, check=False)
    else:
        os.killpg(proc.pid, signal.SIGKILL)


def run_tests(engine_dir, package, tests, timeout, memlimit):
    env = dict(os.environ, CGO_ENABLED="0", GOWORK="off", GOMEMLIMIT=memlimit)
    command = ["go", "test", package, "-run", tests, "-count=1", "-timeout", f"{timeout}s"]
    group = {"creationflags": subprocess.CREATE_NEW_PROCESS_GROUP} if os.name == "nt" else {"start_new_session": True}
    proc = subprocess.Popen(
        command,
        cwd=engine_dir,
        env=env,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
        encoding="utf-8",
        errors="replace",
        **group,
    )
    try:
        output, _ = proc.communicate(timeout=timeout + 30)
        return proc.returncode, output, False
    except subprocess.TimeoutExpired:
        kill_tree(proc)
        output, _ = proc.communicate()
        return proc.returncode, output, True


def classify(returncode, output, outer_timeout):
    if outer_timeout or "panic: test timed out" in output:
        return "timeout"
    if returncode == 0:
        return "survived"
    if any(marker in output for marker in ("[build failed]", "[setup failed]", "[vet failed]")):
        return "invalid"
    return "killed"


def apply_mutations(copy, mutations, timeout, memlimit):
    originals = {}
    results = []
    for mutation in mutations:
        name = mutation["name"]
        target = copy / mutation["file"]
        if target not in originals:
            originals[target] = target.read_text(encoding="utf-8")
        original = originals[target]
        occurrences = original.count(mutation["find"])
        if occurrences != 1:
            results.append((name, "invalid", f"target text occurs {occurrences} times"))
            continue
        target.write_text(original.replace(mutation["find"], mutation["replace"]), encoding="utf-8")
        try:
            code, output, outer_timeout = run_tests(
                copy / "engine",
                mutation.get("package", "./internal/harness/"),
                mutation["tests"],
                timeout,
                memlimit,
            )
        finally:
            target.write_text(original, encoding="utf-8")
        results.append((name, classify(code, output, outer_timeout), output[-REPORTED_OUTPUT_CHARS:]))
    return results


def main():
    args = parse_args()
    mutations = json.loads(args.mutations.read_text(encoding="utf-8"))
    repo = args.repo.resolve()
    with tempfile.TemporaryDirectory(prefix="agenthub-reverse-") as tmp:
        copy = Path(tmp)
        for module in MODULES:
            shutil.copytree(repo / module, copy / module, ignore=SKIP)
        results = apply_mutations(copy, mutations, args.timeout, args.memlimit)

    for name, verdict, detail in results:
        print(f"{name}: {verdict}")
        if verdict != "killed":
            print(detail.rstrip())
    killed = sum(1 for _, verdict, _ in results if verdict == "killed")
    print(f"reverse check: {killed}/{len(results)} mutations killed")
    return 0 if killed == len(results) else 1


if __name__ == "__main__":
    sys.exit(main())
