#!/usr/bin/env python3
"""Protect public release assets and publish only a verified GitHub draft."""

import argparse
import hashlib
import json
import os
import subprocess
import sys
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import Request, urlopen

from workbench_version import workbench_manifest


def github(path: str, changes: dict | None = None) -> dict:
    url = f"https://api.github.com/repos/{os.environ['GITHUB_REPOSITORY']}/releases/{path}"
    headers = {
        "Authorization": "Bearer " + os.environ["GITHUB_TOKEN"],
        "Accept": "application/vnd.github+json",
        "Content-Type": "application/json",
    }
    request = Request(url, headers=headers, method="PATCH" if changes else "GET",
                      data=json.dumps(changes).encode() if changes else None)
    with urlopen(request, timeout=30) as response:
        return json.load(response)


def ensure_unpublished(tag: str) -> None:
    try:
        existing = github("tags/" + tag)
    except HTTPError as exc:
        if exc.code == 404:
            return
        raise
    if existing.get("draft") is not True:
        raise ValueError(f"{tag} is already public. Keep its assets and choose a new version.")


def verify_draft(draft: dict, draft_id: int, tag: str, directory: Path) -> None:
    if draft.get("id") != draft_id or draft.get("tag_name") != tag or draft.get("draft") is not True:
        raise ValueError("expected the unpublished draft for the triggering tag")
    stem = f"agenthub-{tag[1:]}"
    names = [f"{stem}-windows-amd64.zip", f"{stem}-linux-amd64.tar.gz", "SHA256SUMS"]
    assets = draft["assets"]
    if sorted(asset["name"] for asset in assets) != sorted(names):
        raise ValueError("unexpected release asset list")
    for asset in assets:
        path = directory / asset["name"]
        digest = hashlib.sha256(path.read_bytes()).hexdigest()
        if (asset.get("state") != "uploaded" or asset.get("size") != path.stat().st_size
                or asset.get("digest") != "sha256:" + digest):
            raise ValueError(f"unverified draft asset: {path.name}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--check", action="store_true")
    mode.add_argument("--draft-id", type=int)
    args = parser.parse_args()
    tag = os.environ["GITHUB_REF_NAME"]
    if tag != "v" + workbench_manifest(Path.cwd())["version"]:
        raise ValueError("unexpected workbench tag")
    ensure_unpublished(tag)
    if args.check:
        return
    draft_id = str(args.draft_id)
    verify_draft(github(draft_id), args.draft_id, tag, Path("dist"))
    ref = "refs/tags/" + tag
    local = subprocess.check_output(["git", "rev-parse", ref], text=True).strip()
    remote = subprocess.check_output(["git", "ls-remote", "--refs", "origin", ref], text=True).split()
    if remote != [local, ref]:
        raise ValueError("remote tag moved during upload")
    candidate = "-rc." in tag
    result = github(draft_id, {"draft": False, "prerelease": candidate, "make_latest": "false" if candidate else "true"})
    if (result.get("id") != args.draft_id or result.get("tag_name") != tag
            or result.get("draft") is not False or result.get("prerelease") is not candidate):
        raise ValueError("publication not confirmed, check GitHub before retrying")
    print(result["html_url"])


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, KeyError, subprocess.SubprocessError) as exc:
        sys.exit(f"release verification failed: {exc}")
