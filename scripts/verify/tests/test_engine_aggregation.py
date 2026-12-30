#!/usr/bin/env python3
"""Run both required aggregators' Bash steps with Actions result combinations."""

import os
import shutil
import subprocess
import unittest
from pathlib import Path

import yaml

CHECKS = Path(__file__).resolve().parents[3] / ".github/workflows/checks.yml"


class AggregationTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        jobs = yaml.safe_load(CHECKS.read_text(encoding="utf-8"))["jobs"]
        cls.scripts = {}
        for gate in ("backend-required", "frontend-required"):
            cls.scripts[gate], = (step["run"] for step in jobs[gate]["steps"] if "run" in step)
        cls.bash = "bash"
        # Windows' WSL launcher does not forward arbitrary environment variables.
        if os.name == "nt" and (git := shutil.which("git")):
            git_bash = Path(git).parents[1] / "bin/bash.exe"
            if git_bash.is_file():
                cls.bash = str(git_bash)

    def check_result(self, expected, gate="backend-required", **overrides):
        env = {
            "EVENT_NAME": "pull_request",
            "CHANGES_STATUS": "success",
            "CHANGE_RESULT": "false",
            "DAEMON_RESULT": "success",
            "SERVER_RESULT": "success",
            "INTEGRATION_RESULT": "skipped",
            "ENGINE_SELECTED": "false",
            "ENGINE_RESULT": "skipped",
            "CHECK_RESULT": "skipped",
            "UI_SELECTED": "false",
            "UI_RESULT": "skipped",
            **overrides,
        }
        with self.subTest(gate=gate, **overrides):
            result = subprocess.run(
                [self.bash, "-e", "-c", self.scripts[gate]],
                env=os.environ | env, capture_output=True, text=True, timeout=10,
            )
            self.assertEqual(result.returncode, expected, result.stdout + result.stderr)

    def test_docs_only(self):
        self.check_result(0)
        self.check_result(0, "frontend-required")
        for result in ("success", "failure", "cancelled", ""):
            self.check_result(1, ENGINE_RESULT=result)
            self.check_result(1, "frontend-required", UI_RESULT=result)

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

    def test_ui_and_legacy_frontend(self):
        for selected, result in (("false", "skipped"), ("true", "success")):
            env = dict(UI_SELECTED=selected, UI_RESULT=result, CHANGE_RESULT="true", CHECK_RESULT="success")
            self.check_result(0, "frontend-required", **env)
            for key in ("CHECK_RESULT", "UI_RESULT"):
                self.check_result(1, "frontend-required", **(env | {key: "failure"}))
        self.check_result(0, "frontend-required", UI_SELECTED="true", UI_RESULT="success")
        for result in ("failure", "skipped", "cancelled", ""):
            self.check_result(1, "frontend-required", UI_SELECTED="true", UI_RESULT=result)

    def test_dispatch_requires_all_lanes_regardless_of_filters(self):
        for gate, keys in (
            ("backend-required", ("ENGINE_RESULT", "DAEMON_RESULT", "SERVER_RESULT", "INTEGRATION_RESULT")),
            ("frontend-required", ("UI_RESULT", "CHECK_RESULT")),
        ):
            env = dict(EVENT_NAME="workflow_dispatch", **dict.fromkeys(keys, "success"))
            self.check_result(0, gate, **env)
            self.check_result(0, gate, **env, CHANGE_RESULT="", ENGINE_SELECTED="", UI_SELECTED="")
            for key in keys:
                self.check_result(1, gate, **(env | {key: "skipped"}))

    def test_bad_filter_outputs(self):
        for gate, lane, legacy in (
            ("backend-required", "ENGINE", "INTEGRATION_RESULT"),
            ("frontend-required", "UI", "CHECK_RESULT"),
        ):
            self.check_result(1, gate, CHANGES_STATUS="failure")
            self.check_result(1, gate, CHANGES_STATUS="")
            for selected in ("", "invalid"):
                for result in ("skipped", "success"):
                    self.check_result(1, gate, **{f"{lane}_SELECTED": selected, f"{lane}_RESULT": result})
                    self.check_result(1, gate, CHANGE_RESULT=selected, **{legacy: result})


if __name__ == "__main__":
    unittest.main()
