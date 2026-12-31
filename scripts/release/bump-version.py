#!/usr/bin/env python3
"""Set or check the local workbench version without releasing collaboration packages."""

import argparse
import json
from pathlib import Path

from workbench_version import MANIFEST, validate_version, workbench_manifest


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version", nargs="?", help="target version, e.g. 0.1.0-rc.1")
    parser.add_argument("--check", action="store_true", help="verify the current version")
    parser.add_argument("--expected", help="expected version for --check, without v")
    parser.add_argument("--repo-root", type=Path, default=Path(__file__).resolve().parents[2])
    args = parser.parse_args()
    if (args.check and args.version is not None) or (not args.check and (not args.version or args.expected is not None)):
        parser.error("use either VERSION or --check [--expected VERSION]")

    path = args.repo_root / MANIFEST
    try:
        manifest = workbench_manifest(args.repo_root)
        current = manifest["version"]
        if args.check:
            if args.expected is not None and current != validate_version(args.expected):
                raise ValueError(f"workbench version is {current}, expected {args.expected}")
            print(f"workbench version ok: {current}")
            return
        manifest["version"] = validate_version(args.version)
        temp = path.with_suffix(".json.tmp")
        temp.write_text(json.dumps(manifest, indent=2, ensure_ascii=False) + "\n", encoding="utf-8", newline="\n")
        temp.replace(path)
        print(f"workbench version: {current} -> {args.version}")
    except (OSError, ValueError) as exc:
        parser.error(str(exc))


if __name__ == "__main__":
    main()
