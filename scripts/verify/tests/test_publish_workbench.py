#!/usr/bin/env python3
"""Exercise the publisher offline with a real checkout and a local bare origin."""

import hashlib
import importlib.util
import io
import json
import os
import subprocess
import sys
import tempfile
import threading
import unittest
from contextlib import ExitStack, redirect_stdout
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from unittest.mock import call, patch
from urllib.error import HTTPError, URLError

SCRIPT = Path(__file__).resolve().parents[2] / "release/publish-workbench.py"
SPEC = importlib.util.spec_from_file_location("publish_workbench", SCRIPT)
PUBLISH = importlib.util.module_from_spec(SPEC)
with patch.object(sys, "path", [str(SCRIPT.parent), *sys.path]):
    SPEC.loader.exec_module(PUBLISH)

RC = "v0.1.0-rc.1"
URL = "https://example.org/releases/12"


def git(*args):
    return subprocess.check_output(
        ["git", "-c", "user.name=Test", "-c", "user.email=test@example.org", *args], text=True, timeout=10,
    ).strip()


def publication_calls(tag, prerelease, latest):
    changes = {"draft": False, "prerelease": prerelease, "make_latest": latest}
    return [call("tags/" + tag), call("12"), call("12", changes)]


class PublishTests(unittest.TestCase):
    def setUp(self):
        stack = ExitStack()
        self.addCleanup(stack.close)
        root = Path(stack.enter_context(tempfile.TemporaryDirectory(prefix="agenthub-publish-")))
        stack.callback(os.chdir, Path.cwd())
        # Keep inherited repository paths, Git hooks and URL rewrites out of the fixture.
        env = {k: v for k, v in os.environ.items() if not k.startswith(("GIT_", "GITHUB_"))}
        env.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1", GIT_ALLOW_PROTOCOL="file")
        stack.enter_context(patch.dict(os.environ, env, clear=True))
        (root / "work").mkdir()
        os.chdir(root / "work")
        self.github = stack.enter_context(patch.object(PUBLISH, "github"))
        self.output = stack.enter_context(redirect_stdout(io.StringIO()))

    def release(self, tag):
        os.environ["GITHUB_REF_NAME"] = tag
        Path("ui").mkdir()
        Path("ui/package.json").write_text(json.dumps({"version": tag[1:]}), encoding="utf-8")
        git("init", "-q")
        git("add", "ui/package.json")
        git("commit", "-qm", "Release")
        git("tag", "-a", tag, "-m", "Original")
        git("clone", "-q", "--bare", ".", "../origin.git")
        git("remote", "add", "origin", "../origin.git")

        assets = []
        Path("dist").mkdir()
        for name in (f"agenthub-{tag[1:]}-windows-amd64.zip", f"agenthub-{tag[1:]}-linux-amd64.tar.gz", "SHA256SUMS"):
            data = name.encode()
            (Path("dist") / name).write_bytes(data)
            assets.append({"name": name, "size": len(data), "state": "uploaded",
                           "digest": "sha256:" + hashlib.sha256(data).hexdigest()})
        return {"id": 12, "tag_name": tag, "draft": True, "assets": assets}

    def invoke(self, *responses, check=False):
        self.github.reset_mock()
        self.github.side_effect = responses
        args = ["--check"] if check else ["--draft-id", "12"]
        with patch.object(sys, "argv", [str(SCRIPT), *args]):
            PUBLISH.main()

    def test_public_release_blocks_both_check_and_publish(self):
        draft = self.release(RC)
        for check in (True, False):
            with self.subTest(check=check):
                with self.assertRaises(ValueError):
                    self.invoke(draft | {"draft": False}, check=check)
                self.github.assert_called_once_with("tags/" + RC)

    def test_only_404_allows_a_failed_lookup(self):
        self.release(RC)
        self.invoke(HTTPError(URL, 404, "Not found", {}, None), check=True)
        self.github.assert_called_once_with("tags/" + RC)
        for error in (HTTPError(URL, 403, "Forbidden", {}, None), HTTPError(URL, 500, "Error", {}, None),
                      URLError("offline")):
            with self.subTest(error=error):
                with self.assertRaises(type(error)):
                    self.invoke(error, check=True)
                self.github.assert_called_once_with("tags/" + RC)

    def test_lightweight_tag_is_refused_even_if_origin_matches(self):
        draft = self.release(RC)
        git("tag", "-f", RC, "HEAD")
        git("-C", "../origin.git", "tag", "-f", RC, "HEAD")
        self.assertEqual(git("rev-parse", RC), git("-C", "../origin.git", "rev-parse", RC))
        for check in (True, False):
            with self.subTest(check=check):
                with self.assertRaises(ValueError):
                    self.invoke(draft, draft, check=check)
                self.github.assert_not_called()

    def test_replaced_annotated_tag_on_the_same_commit_blocks_patch(self):
        draft = self.release(RC)
        git("-C", "../origin.git", "tag", "-fa", RC, "-m", "Replacement", "HEAD")
        self.assertEqual(git("rev-parse", RC + "^{}"), git("-C", "../origin.git", "rev-parse", RC + "^{}"))
        self.assertNotEqual(git("rev-parse", RC), git("-C", "../origin.git", "rev-parse", RC))
        with self.assertRaises(ValueError):
            self.invoke(draft, draft)
        self.assertEqual(self.github.call_args_list, [call("tags/" + RC), call("12")])

    def test_unconfirmed_patch_does_not_report_success_or_retry(self):
        draft = self.release(RC)
        published = draft | {"draft": False, "prerelease": True, "html_url": URL}
        for change in ({"draft": True}, {"id": 13}, {"tag_name": "v0.1.0"}, {"prerelease": False}):
            with self.subTest(change=change):
                with self.assertRaises(ValueError):
                    self.invoke(draft, draft, published | change)
                self.assertEqual(self.github.call_args_list, publication_calls(RC, prerelease=True, latest="false"))
                self.assertEqual(self.output.getvalue(), "")

    def assert_published(self, tag, prerelease, latest):
        draft = self.release(tag)
        result = draft | {"draft": False, "prerelease": prerelease, "html_url": URL}
        self.invoke(HTTPError(URL, 404, "Not found", {}, None), draft, result)
        self.assertEqual(self.github.call_args_list, publication_calls(tag, prerelease, latest))
        self.assertEqual(self.output.getvalue(), URL + "\n")

    def test_publish_rc(self):
        self.assert_published(RC, prerelease=True, latest="false")

    def test_publish_stable(self):
        self.assert_published("v0.1.0", prerelease=False, latest="true")


class TransportTests(unittest.TestCase):
    def setUp(self):
        calls = []

        class Handler(BaseHTTPRequestHandler):
            def do_GET(self):
                calls.append((self.command, self.path))
                self.rfile.read(int(self.headers.get("Content-Length", 0)))
                if self.path.endswith("/redirect"):
                    self.send_response(302)
                    self.send_header("Location", "/followed")
                    self.end_headers()
                    return
                self.send_response(200)
                self.end_headers()
                size = (1 << 20) + int(self.path.endswith("/oversized"))
                self.wfile.write(b'{"ok": true}'.ljust(size))

            do_PATCH = do_GET

            def log_message(self, *args):
                pass

        self.calls = calls
        server = self.enterContext(HTTPServer(("127.0.0.1", 0), Handler))
        worker = threading.Thread(target=server.serve_forever, args=(0.01,))
        worker.start()
        self.addCleanup(worker.join)
        self.addCleanup(server.shutdown)
        self.enterContext(patch.object(PUBLISH, "API_ROOT", f"http://127.0.0.1:{server.server_port}"))
        self.enterContext(patch.dict(os.environ, GITHUB_REPOSITORY="owner/repo", GITHUB_TOKEN="test", NO_PROXY="127.0.0.1"))

    def test_never_follows_a_redirect(self):
        for method, changes in (("GET", None), ("PATCH", {"draft": False})):
            self.calls.clear()
            with self.subTest(method=method):
                with self.assertRaises(HTTPError) as caught:
                    PUBLISH.github("redirect", changes)
                self.assertEqual(caught.exception.code, 302)
                caught.exception.close()
                self.assertEqual(self.calls, [(method, "/repos/owner/repo/releases/redirect")])

    def test_size_limit_includes_responses_without_content_length(self):
        self.assertEqual(PUBLISH.github("exact"), {"ok": True})
        with self.assertRaises(ValueError):
            PUBLISH.github("oversized", {"draft": False})


if __name__ == "__main__":
    unittest.main()
