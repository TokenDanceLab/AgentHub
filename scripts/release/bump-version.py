#!/usr/bin/env python3
"""Single-source SemVer version synchronizer for AgentHub frontend workspaces.

Usage:
  python scripts/release/bump-version.py --check
  python scripts/release/bump-version.py --check --expected 0.7.1
  python scripts/release/bump-version.py 0.8.0-rc.1
"""

import argparse
import json
import os
import re
import sys

SEMVER_PATTERN = re.compile(r"^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-rc\.(0|[1-9]\d*))?$")
WORKSPACE_PACKAGE_FILES = (
    "app/package.json",
    "app/desktop-ui/package.json",
    "app/shared/package.json",
    "app/web/package.json",
    "app/workbench/package.json",
)


def default_repo_root() -> str:
    return os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))


def validate_semver(version: str) -> str:
    cleaned = version.strip()
    if not SEMVER_PATTERN.fullmatch(cleaned):
        raise ValueError(f"invalid version {version!r}; expected X.Y.Z or X.Y.Z-rc.N (no leading 'v')")
    return cleaned


def read_versions(repo_root: str) -> dict[str, str]:
    versions: dict[str, str] = {}
    for rel in WORKSPACE_PACKAGE_FILES:
        full_path = os.path.join(repo_root, rel.replace("/", os.sep))
        if not os.path.isfile(full_path):
            raise FileNotFoundError(f"missing workspace package manifest: {rel}")
        with open(full_path, encoding="utf-8") as handle:
            data = json.load(handle)
        raw = str(data.get("version", "")).strip()
        validate_semver(raw)
        versions[rel] = raw
    return versions


def check_versions(repo_root: str, expected: str = "") -> int:
    versions = read_versions(repo_root)
    unique = sorted(set(versions.values()))
    if len(unique) != 1:
        print("ERROR: workspace package versions are out of sync:", file=sys.stderr)
        for rel, ver in versions.items():
            print(f"  {rel}: {ver}", file=sys.stderr)
        return 1

    current = unique[0]
    if expected:
        target = validate_semver(expected)
        if current != target:
            print(f"ERROR: workspace version is {current}, expected {target}", file=sys.stderr)
            return 1

    print(f"workspace versions ok ({len(versions)} packages at {current})")
    return 0


def bump_versions(repo_root: str, target_version: str) -> int:
    target = validate_semver(target_version)
    staged: list[tuple[str, str, dict]] = []
    for rel in WORKSPACE_PACKAGE_FILES:
        full_path = os.path.join(repo_root, rel.replace("/", os.sep))
        if not os.path.isfile(full_path):
            raise FileNotFoundError(f"missing workspace package manifest: {rel}")
        with open(full_path, encoding="utf-8") as handle:
            data = json.load(handle)
        if not isinstance(data, dict):
            raise ValueError(f"workspace package manifest must be a JSON object: {rel}")
        data["version"] = target
        staged.append((rel, full_path, data))

    for rel, full_path, data in staged:
        tmp_path = f"{full_path}.tmp"
        with open(tmp_path, "w", encoding="utf-8", newline="\n") as handle:
            json.dump(data, handle, indent=2, ensure_ascii=False)
            handle.write("\n")
        os.replace(tmp_path, full_path)
        print(f"updated {rel} -> {target}")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("version", nargs="?", help="target SemVer version (X.Y.Z or X.Y.Z-rc.N)")
    parser.add_argument("--check", action="store_true", help="verify all workspace package.json versions match")
    parser.add_argument("--expected", default="", help="expected version when running with --check")
    parser.add_argument("--repo-root", default=default_repo_root(), help="repository root path")
    args = parser.parse_args()

    repo_root = os.path.abspath(args.repo_root)
    if args.check:
        if args.version:
            parser.error("do not pass positional version with --check; use --expected")
        return check_versions(repo_root, args.expected)

    if not args.version:
        parser.error("pass a target version (e.g. 0.8.0-rc.1) or use --check")
    return bump_versions(repo_root, args.version)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as exc:  # noqa: BLE001
        print(f"ERROR: {exc}", file=sys.stderr)
        sys.exit(1)
