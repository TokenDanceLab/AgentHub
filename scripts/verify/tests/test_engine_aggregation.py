#!/usr/bin/env python3
"""Exercise the backend-required shell step with real Actions result combinations."""

import os
import shutil
import subprocess
import unittest
from pathlib import Path

import yaml

CHECKS = Path(__file__).resolve().parents[3] / ".github/workflows/checks.yml"


class EngineAggregationTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        steps = yaml.safe_load(CHECKS.read_text(encoding="utf-8"))["jobs"]["backend-required"]["steps"]
        cls.script, = (step["run"] for step in steps if "run" in step)
        cls.bash = "bash"
        # Windows' WSL launcher does not forward arbitrary environment variables.
        if os.name == "nt" and (git := shutil.which("git")):
            git_bash = Path(git).parents[1] / "bin/bash.exe"
            if git_bash.is_file():
                cls.bash = str(git_bash)

    def check_result(self, expected, **overrides):
        env = {
            "EVENT_NAME": "pull_request",
            "CHANGES_STATUS": "success",
            "CHANGE_RESULT": "false",
            "DAEMON_RESULT": "success",
            "SERVER_RESULT": "success",
            "INTEGRATION_RESULT": "skipped",
            "ENGINE_SELECTED": "false",
            "ENGINE_RESULT": "skipped",
            **overrides,
        }
        with self.subTest(**overrides):
            result = subprocess.run(
                [self.bash, "-e", "-c", self.script],
                env=os.environ | env, capture_output=True, text=True, timeout=10,
            )
            self.assertEqual(result.returncode, expected, result.stdout + result.stderr)

    def test_docs_only(self):
        self.check_result(0)
        for result in ("success", "failure", "cancelled", ""):
            self.check_result(1, ENGINE_RESULT=result)

    def test_engine_only(self):
        self.check_result(0, ENGINE_SELECTED="true", ENGINE_RESULT="success")
        for result in ("failure", "skipped", "cancelled", ""):
            self.check_result(1, ENGINE_SELECTED="true", ENGINE_RESULT=result)

    def test_go_only_and_both(self):
        for selected, result in (("false", "skipped"), ("true", "success")):
            env = dict(CHANGE_RESULT="true", INTEGRATION_RESULT="success", ENGINE_SELECTED=selected, ENGINE_RESULT=result)
            self.check_result(0, **env)
            for key in ("DAEMON_RESULT", "SERVER_RESULT", "INTEGRATION_RESULT", "ENGINE_RESULT"):
                self.check_result(1, **(env | {key: "failure"}))

    def test_dispatch_requires_all_lanes_regardless_of_filters(self):
        env = dict(EVENT_NAME="workflow_dispatch", ENGINE_RESULT="success", INTEGRATION_RESULT="success")
        self.check_result(0, **env)
        for key in ("ENGINE_RESULT", "DAEMON_RESULT", "SERVER_RESULT", "INTEGRATION_RESULT"):
            self.check_result(1, **(env | {key: "skipped"}))

    def test_bad_filter_outputs(self):
        self.check_result(1, CHANGES_STATUS="failure")
        for selected in ("", "invalid"):
            self.check_result(1, ENGINE_SELECTED=selected)
            self.check_result(1, ENGINE_SELECTED=selected, ENGINE_RESULT="success")


if __name__ == "__main__":
    unittest.main()
