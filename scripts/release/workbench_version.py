"""Version policy shared by the workbench package, release gate and version editor."""

import json
import re
from pathlib import Path

VERSION = re.compile(r"0\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-rc\.(0|[1-9][0-9]*))?")
MANIFEST = Path("ui/package.json")


def validate_version(version: str) -> str:
    if not VERSION.fullmatch(version):
        raise ValueError(f"invalid workbench semver {version!r}, expected 0.X.Y or 0.X.Y-rc.N")
    return version


def workbench_manifest(root: Path) -> dict:
    data = json.loads((root / MANIFEST).read_text(encoding="utf-8"))
    if not isinstance(data, dict) or not isinstance(data.get("version"), str):
        raise ValueError(f"missing workbench version in {MANIFEST}")
    validate_version(data["version"])
    return data
