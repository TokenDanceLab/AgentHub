#!/usr/bin/env python3
"""Set or check the local workbench version without releasing collaboration packages."""

import argparse
import json
import re
from pathlib import Path


def validate_semver(version: str) -> str:
    if not re.fullmatch(r"0\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-rc\.(0|[1-9][0-9]*))?", version):
        raise ValueError(f"invalid workbench version {version!r}, expected 0.X.Y or 0.X.Y-rc.N")
    return version


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version", nargs="?", help="target version, e.g. 0.8.0-rc.1")
    parser.add_argument("--check", action="store_true", help="verify the current version")
    parser.add_argument("--expected", help="expected version for --check, without v")
    parser.add_argument("--repo-root", type=Path, default=Path(__file__).resolve().parents[2])
    args = parser.parse_args()
    if args.check == (args.version is not None) or (args.expected is not None and not args.check):
        parser.error("use either VERSION or --check [--expected VERSION]")

    path = args.repo_root / "ui/package.json"
    try:
        manifest = json.loads(path.read_text(encoding="utf-8"))
        if not isinstance(manifest, dict):
            raise ValueError("expected a workbench package manifest")
        current = validate_semver(str(manifest.get("version", "")))
        if args.check:
            if args.expected is not None and current != validate_semver(args.expected):
                raise ValueError(f"workbench version is {current}, expected {args.expected}")
            print(f"workbench version ok: {current}")
            return
        manifest["version"] = validate_semver(args.version)
        temp = path.with_suffix(".json.tmp")
        temp.write_text(json.dumps(manifest, indent=2, ensure_ascii=False) + "\n", encoding="utf-8", newline="\n")
        temp.replace(path)
        print(f"workbench version: {current} -> {args.version}")
    except (OSError, ValueError) as exc:
        parser.error(str(exc))


if __name__ == "__main__":
    main()
