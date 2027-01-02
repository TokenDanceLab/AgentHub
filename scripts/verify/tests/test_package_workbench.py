#!/usr/bin/env python3
"""Exercise the release formats and failure paths without a Go or Node installation."""

import hashlib
import platform
import runpy
import shutil
import subprocess
import sys
import tarfile
import tempfile
import threading
import unittest
import zipfile
from functools import partial
from http.server import HTTPServer, SimpleHTTPRequestHandler
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
SCRIPT = ROOT / "scripts/release/package-workbench.py"
sys.path.insert(0, str(SCRIPT.parent))
PACKAGE = runpy.run_path(str(SCRIPT))
PUBLISH = runpy.run_path(str(SCRIPT.with_name("publish-workbench.py")))
TAG = "v" + PACKAGE["workbench_manifest"](ROOT)["version"]
COMMON = {"LICENSE", "UI-LICENSES.txt", "README.txt"}


class PackageTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.stage = Path(temp.name)

    def archive(self, target, suffix):
        for file in ("agenthub", "agenthub.exe", "agenthub-desktop.exe", "LICENSE", "UI-LICENSES.txt", ".env", "old.exe"):
            (self.stage / file).write_bytes(file.encode())
        name = f"agenthub-{TAG[1:]}-{target}"
        path = self.stage / (name + suffix)
        PACKAGE["write_archive"](self.stage, path, name, TAG, target)
        return path, name

    def test_windows_zip_contains_only_the_two_hosts_and_notices(self):
        path, name = self.archive("windows-amd64", ".zip")
        files = COMMON | {"agenthub.exe", "agenthub-desktop.exe"}
        with zipfile.ZipFile(path) as package:
            self.assertCountEqual(package.namelist(), [f"{name}/{file}" for file in files])
            self.assertFalse(any(member.endswith(".cmd") for member in package.namelist()))
            self.assertIsNone(package.testzip())
            for file in ("agenthub.exe", "agenthub-desktop.exe", "LICENSE", "UI-LICENSES.txt"):
                self.assertEqual(package.read(f"{name}/{file}"), file.encode())

    def test_linux_tar_has_an_executable_cli_and_no_builder_identity(self):
        path, name = self.archive("linux-amd64", ".tar.gz")
        with tarfile.open(path) as package:
            self.assertCountEqual(package.getnames(), [f"{name}/{file}" for file in COMMON | {"agenthub"}])
            for member in package:
                self.assertTrue(member.isfile())
                self.assertEqual((member.uid, member.gid, member.uname, member.gname), (0, 0, "", ""))
                self.assertEqual(member.mode, 0o755 if member.name == f"{name}/agenthub" else 0o644)
            self.assertEqual(package.extractfile(f"{name}/agenthub").read(), b"agenthub")

    def test_darwin_arm64_tar_has_an_executable_cli_and_no_builder_identity(self):
        path, name = self.archive("darwin-arm64", ".tar.gz")
        with tarfile.open(path) as package:
            self.assertCountEqual(package.getnames(), [f"{name}/{file}" for file in COMMON | {"agenthub"}])
            for member in package:
                self.assertTrue(member.isfile())
                self.assertEqual((member.uid, member.gid, member.uname, member.gname), (0, 0, "", ""))
                self.assertEqual(member.mode, 0o755 if member.name == f"{name}/agenthub" else 0o644)
            self.assertEqual(package.extractfile(f"{name}/agenthub").read(), b"agenthub")
            readme = package.extractfile(f"{name}/README.txt").read().decode("utf-8")
            self.assertIn("darwin-arm64", readme)
            self.assertIn("macOS", readme)

    def test_rejects_stray_files_that_go_would_embed(self):
        ui = self.stage / "ui"
        (ui / "bundle/assets").mkdir(parents=True)
        for name in ("bundle/index.html", "bundle/licenses.txt", "bundle/assets/main-1AbC2-xY.js"):
            (ui / name).touch()
        PACKAGE["check_embed_inputs"](ui)
        for name in (".env", "bundle/notes.txt", "bundle/assets/local.js"):
            with self.subTest(name=name):
                (ui / name).touch()
                with self.assertRaises(RuntimeError):
                    PACKAGE["check_embed_inputs"](ui)
                (ui / name).unlink()

    def reject(self, tag, target, out):
        result = subprocess.run(
            [sys.executable, SCRIPT, "--tag", tag, "--target", target, "--out", out],
            capture_output=True, timeout=10,
        )
        self.assertEqual(result.returncode, 2, result.stderr)

    def test_rejects_invalid_tags_targets_and_unsafe_output(self):
        host_arch = PACKAGE["ARCH_MAP"].get(platform.machine().lower(), platform.machine().lower())
        native = f"{platform.system().lower()}-{host_arch}"
        for tag in ("v0.0.0-rc.999", "0.1.0", "v1.0.0", "v0.01.0", "v0.1.0-rc.01", "v0.1.0/other", "v0.1.0 -s"):
            with self.subTest(tag=tag):
                self.reject(tag, native, self.stage)
        self.reject(TAG, "linux-arm64", self.stage)
        for cross in (target for target in PACKAGE["TARGETS"] if target != native):
            with self.subTest(cross=cross):
                self.reject(TAG, cross, self.stage)
        self.reject(TAG, native, ROOT)
        suffix = PACKAGE["TARGETS"][native]
        existing = self.stage / f"agenthub-{TAG[1:]}-{native}{suffix}"
        existing.write_bytes(b"preserve")
        self.reject(TAG, native, self.stage)
        self.assertEqual(list(self.stage.iterdir()), [existing])
        self.assertEqual(existing.read_bytes(), b"preserve")

    def test_only_the_matching_complete_draft_can_be_published(self):
        assets = []
        for name in (f"agenthub-{TAG[1:]}-windows-amd64.zip", f"agenthub-{TAG[1:]}-linux-amd64.tar.gz", "SHA256SUMS"):
            data = name.encode()
            (self.stage / name).write_bytes(data)
            assets.append({"name": name, "size": len(data), "digest": "sha256:" + hashlib.sha256(data).hexdigest(),
                           "state": "uploaded"})
        draft = {"id": 12, "draft": True, "tag_name": TAG, "assets": assets}
        verify = PUBLISH["verify_draft"]
        verify(draft, 12, TAG, self.stage)
        for change in ({"id": 13}, {"draft": False}, {"tag_name": TAG + ".2"},
                       {"assets": assets[:-1]}, {"assets": assets + assets[:1]}):
            with self.subTest(change=change), self.assertRaises(ValueError):
                verify(draft | change, 12, TAG, self.stage)
        for change in ({"size": 0}, {"state": "new"}, {"digest": None}, {"digest": "sha256:" + "0" * 64}):
            with self.subTest(change=change), self.assertRaises(ValueError):
                verify(draft | {"assets": [*assets[:2], assets[2] | change]}, 12, TAG, self.stage)

    def test_checks_the_served_entry_and_assets_against_the_bundle(self):
        bundle = self.stage / "bundle"
        served = self.stage / "served"
        (bundle / "assets").mkdir(parents=True)
        (bundle / "index.html").write_bytes(b'<script src="/assets/a.js"></script><link href="/assets/b.css">')
        (bundle / "assets/a.js").write_bytes(b"main()")
        (bundle / "assets/b.css").write_bytes(b"body{}")
        (bundle / "licenses.txt").write_bytes(b"UI notices")
        shutil.copytree(bundle, served)

        def verify():
            with HTTPServer(("127.0.0.1", 0), partial(SimpleHTTPRequestHandler, directory=served)) as server:
                worker = threading.Thread(target=server.serve_forever, args=(0.01,))
                worker.start()
                try:
                    PACKAGE["verify_ui"](server.server_port, bundle)
                finally:
                    server.shutdown()
                    worker.join()

        verify()
        (served / "assets/a.js").write_bytes(b"stale()")
        with self.assertRaises(RuntimeError):
            verify()
        (served / "assets/a.js").unlink()
        with self.assertRaises(RuntimeError):
            verify()
        for root in (bundle, served):
            (root / "index.html").write_bytes(b"<html>placeholder</html>")
        with self.assertRaises(RuntimeError):
            verify()


class ReleaseCommitTests(unittest.TestCase):
    TAG = "v0.1.0-rc.1"

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.repo = Path(temp.name)
        self.git("init", "-q", "-b", "main")
        self.commit("release")
        self.git("tag", "-a", self.TAG, "-m", self.TAG)

    def git(self, *args):
        subprocess.run(
            ["git", "-C", str(self.repo), "-c", "user.name=t", "-c", "user.email=t@example.com",
             "-c", "commit.gpgsign=false", "-c", "tag.gpgSign=false", *args],
            check=True, capture_output=True, text=True,
        )

    def commit(self, message):
        (self.repo / "file.txt").write_text(message + "\n", encoding="utf-8")
        self.git("add", "file.txt")
        self.git("commit", "-q", "-m", message)

    def test_accepts_a_clean_checkout_of_the_annotated_tag(self):
        PACKAGE["require_release_commit"](self.repo, self.TAG)

    def test_rejects_a_commit_after_the_tag(self):
        self.commit("later")
        with self.assertRaisesRegex(RuntimeError, "is not the commit tagged"):
            PACKAGE["require_release_commit"](self.repo, self.TAG)

    def test_rejects_uncommitted_changes_at_the_tag(self):
        (self.repo / "file.txt").write_text("dirty\n", encoding="utf-8")
        (self.repo / "stray.go").write_text("package main\n", encoding="utf-8")
        with self.assertRaisesRegex(RuntimeError, "modified or untracked files"):
            PACKAGE["require_release_commit"](self.repo, self.TAG)

    def test_rejects_untracked_files_when_git_is_configured_to_hide_them(self):
        self.git("config", "status.showUntrackedFiles", "no")
        (self.repo / "engine" / "cmd" / "agenthub").mkdir(parents=True)
        (self.repo / "engine" / "cmd" / "agenthub" / "extra.go").write_text("package main\n", encoding="utf-8")
        with self.assertRaisesRegex(RuntimeError, "modified or untracked files"):
            PACKAGE["require_release_commit"](self.repo, self.TAG)

    def test_rejects_a_lightweight_tag(self):
        self.git("tag", "v0.1.0-rc.2")
        with self.assertRaisesRegex(RuntimeError, "not an annotated tag"):
            PACKAGE["require_release_commit"](self.repo, "v0.1.0-rc.2")

    def test_rejects_an_unknown_tag(self):
        with self.assertRaisesRegex(RuntimeError, "cannot verify"):
            PACKAGE["require_release_commit"](self.repo, "v0.9.9")


if __name__ == "__main__":
    unittest.main()
