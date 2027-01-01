#!/usr/bin/env python3
"""AgentHub documentation SSOT gate.

Enforces the documentation invariants stated in AGENTS.md:

- AGENTS.md is the only root rule surface and stays within 80 lines;
- README.md links the developer entry points and llms.txt indexes tracked contracts;
- living contracts and user guides under docs/user/, docs/architecture/, docs/concepts/, and docs/reference/
  open with a one-line summary blockquote in their first 5 lines (for example '> 何时读：...' or '> When to read: ...');
- every tracked contract doc is linked from docs/README.md;
- every tracked RFC is registered in docs/rfcs/README.md; active RFCs live in docs/rfcs/ and are listed in
  the active table and llms.txt, frozen Implemented RFCs live in docs/rfcs/archive/ and are listed in the
  historical table and not in llms.txt, and 3-digit RFC numbers are unique across both directories;
- paths named in AGENTS.md exist;
- backticked repo paths in tracked docs exist on disk;
- docs/governance/verifier-map.md is owned by AGENTS.md and points at real scripts;
- relative links in tracked docs resolve and stay inside this repository;
- relative links with a '#fragment' point to an existing heading or explicit anchor in the target document;
- AGENTS.md is referenced by topic name, not by section number;
- other tracked docs stay within 1500 lines.
"""

import os
import posixpath
import re
import subprocess
import sys

ROOT = os.path.dirname(os.path.abspath(__file__))
while not os.path.isfile(os.path.join(ROOT, "AGENTS.md")):
    parent = os.path.dirname(ROOT)
    if parent == ROOT:
        raise SystemExit("cannot locate AgentHub repository root")
    ROOT = parent

MAX_AGENTS_LINES = 80
MAX_DOC_LINES = 1500
ROOT_RULE_FILES = ("CLAUDE.md", "CODEX.md", "GEMINI.md", "CURSOR.md", "PROGRESS.md", "STATE.md")
README_ENTRYPOINTS = ("docs/developer-quickstart.md", "docs/architecture.md", "AGENTS.md")
LLMS_ENTRYPOINTS = {
    *README_ENTRYPOINTS, "README.md", "README_EN.md", "CONTRIBUTING.md",
    "docs/developer-quickstart.en.md", "docs/rfcs/README.md",
}
CONTRACT_PREFIXES = ("docs/user/", "docs/architecture/", "docs/concepts/", "docs/reference/")
ROUTING_HEADER = re.compile(r"^>\s*\S")
VERIFIER_MAP = "docs/governance/verifier-map.md"
RFC_README = "docs/rfcs/README.md"
RFC_ARCHIVE_PREFIX = "docs/rfcs/archive/"
RFC_FILE = re.compile(r"^docs/rfcs/(?:archive/)?(\d{3})-[^/]+\.md$")
HISTORICAL_SECTION = re.compile(r"历史|history|historical|frozen|implemented|archive", re.IGNORECASE)
STATUS_HEADER = re.compile(r"^(?:状态|Status)$", re.IGNORECASE)
IMPLEMENTED = re.compile(r"\bImplemented\b")
SEPARATOR_CELL = re.compile(r":?-{3,}:?")
SECTION_HEADING = re.compile(r"^##\s+(.+?)\s*$")
LINK = re.compile(r"\[[^\]]+\]\(([^)]+)\)")
EXPLICIT_ANCHOR = re.compile(r'<a\s+(?:id|name)="([^"]+)"')
MD_HEADING = re.compile(r"^#{1,6}\s+(.+?)\s*#*\s*$")
INLINE_CODE = re.compile(r"`([^`]*)`")
INLINE_LINK = re.compile(r"\[([^\]]+)\]\([^)]*\)")
SLUG_STRIP = re.compile(r"[^\w\u4e00-\u9fff\- ]")
WHITESPACE = re.compile(r"\s+")
SECTION_REFERENCE = re.compile(r"AGENTS\.md[^\n]{0,80}§\s*\d", re.IGNORECASE)
PATH_TOKEN_PREFIXES = (
    "scripts/",
    "docs/",
    "engine/",
    "shell/",
    "ui/",
    "pkg/",
    ".github/",
)
PATH_TOKEN_SKIP = re.compile(r"[\s*?<>{}()@,:;]")


def fail(message: str) -> None:
    raise RuntimeError(f"doc SSOT: {message}")


def repo_path(relative: str) -> str:
    return os.path.join(ROOT, relative.replace("/", os.sep))


def exists(relative: str) -> bool:
    return os.path.exists(repo_path(relative))


def read(relative: str) -> str:
    with open(repo_path(relative), encoding="utf-8", errors="replace") as handle:
        return handle.read()


def line_count(relative: str) -> int:
    return sum(1 for _ in open(repo_path(relative), encoding="utf-8", errors="replace"))


def tracked_docs() -> list[str]:
    result = subprocess.run(
        ["git", "-C", ROOT, "ls-files", "*.md", "llms.txt"],
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
    )
    if result.returncode != 0:
        fail(f"git ls-files failed: {result.stderr}")
    # CHANGELOG is generated history, not a hand-maintained repo doc.
    return [
        path
        for path in result.stdout.splitlines()
        if path != "CHANGELOG.md" and exists(path)
    ]


def expand_braces(path: str) -> list[str]:
    match = re.match(r"^([^{]*)\{([^}]+)\}(.*)$", path)
    if not match:
        return [path]
    prefix, alternatives, suffix = match.groups()
    return [f"{prefix}{alternative}{suffix}" for alternative in alternatives.split(",")]


def check_root_rule_surface(stats: dict[str, int]) -> None:
    for name in ROOT_RULE_FILES:
        if exists(name):
            fail(f"{name} must not exist; keep AGENTS.md as the single root rule surface and remove {name}")


def check_readme_entrypoints(stats: dict[str, int]) -> None:
    readme = read("README.md")
    for target in README_ENTRYPOINTS:
        if not re.search(r"\[[^\]]+\]\(" + re.escape(target) + r"\)", readme):
            fail(f"README.md is missing the `{target}` entry point link; add a markdown link to {target}")
        if not exists(target):
            fail(f"README.md entry point does not exist: {target}")


def check_llms_index(stats: dict[str, int]) -> None:
    docs = set(tracked_docs())
    if "llms.txt" not in docs:
        fail("llms.txt must exist and be tracked")
    targets = {link.partition("#")[0] for link in LINK.findall(read("llms.txt"))}
    unknown = targets - docs
    if unknown:
        fail(f"llms.txt must link to tracked documents by relative path: {sorted(unknown)}")
    contracts = {p for p in docs if p.startswith(CONTRACT_PREFIXES)}
    missing = (LLMS_ENTRYPOINTS | contracts) - targets
    if missing:
        fail(f"llms.txt is missing entry points: {sorted(missing)}; add them to llms.txt")


def check_contract_routing_headers(stats: dict[str, int]) -> None:
    checked = 0
    for document in tracked_docs():
        if not document.startswith(CONTRACT_PREFIXES):
            continue
        head = read(document).splitlines()[:5]
        if not any(ROUTING_HEADER.match(line.strip()) for line in head):
            fail(
                f"{document} is missing a routing header in its first 5 lines; "
                "add a one-line '> 何时读：...' or '> When to read: ...' blockquote"
            )
        checked += 1
    stats["contracts"] = checked


def local_link_targets(content: str) -> list[str]:
    targets = []
    for raw in LINK.findall(content):
        target = raw.strip()
        if not target or target.startswith(("#", "<")) or re.match(r"^[a-z]+://", target) or target.startswith("mailto:"):
            continue
        path_part = target.split("#", 1)[0]
        if path_part:
            targets.append(path_part)
    return targets


def check_readme_contracts(stats: dict[str, int]) -> None:
    docs = set(tracked_docs())
    if "docs/README.md" not in docs:
        fail("docs/README.md must exist and be tracked")
    linked = {
        posixpath.normpath(posixpath.join("docs", target))
        for target in local_link_targets(read("docs/README.md"))
    }
    contracts = sorted(path for path in docs if path.startswith(CONTRACT_PREFIXES))
    missing = [path for path in contracts if path not in linked]
    if missing:
        fail(
            f"docs/README.md is missing links to contract docs: {missing}; "
            "link every tracked doc under docs/user/, docs/architecture/, docs/concepts/ or docs/reference/ "
            "by its path relative to docs/"
        )
    stats["readme_contracts"] = len(contracts)


def rfc_sections(content: str) -> list[tuple[str, list[str]]]:
    sections: list[tuple[str, list[str]]] = [("", [])]
    for line in content.splitlines():
        heading = SECTION_HEADING.match(line)
        if heading:
            sections.append((heading.group(1), []))
        else:
            sections[-1][1].append(line)
    return sections


def check_rfc_registry(stats: dict[str, int]) -> None:
    docs = set(tracked_docs())
    if RFC_README not in docs:
        fail(f"{RFC_README} must exist and be tracked")
    if "llms.txt" not in docs:
        fail("llms.txt must exist and be tracked")

    rfc_files = sorted(path for path in docs if RFC_FILE.match(path))
    active_files = [path for path in rfc_files if not path.startswith(RFC_ARCHIVE_PREFIX)]
    archived_files = [path for path in rfc_files if path.startswith(RFC_ARCHIVE_PREFIX)]
    by_number: dict[str, list[str]] = {}
    for path in rfc_files:
        match = RFC_FILE.match(path)
        assert match is not None
        by_number.setdefault(match.group(1), []).append(path)
    duplicate_files = {number: paths for number, paths in by_number.items() if len(paths) > 1}
    if duplicate_files:
        fail(
            f"duplicate RFC number across docs/rfcs/ and docs/rfcs/archive/: {duplicate_files}; "
            "keep one file per 3-digit RFC number"
        )

    readme = read(RFC_README)
    linked = {
        posixpath.normpath(posixpath.join("docs/rfcs", target))
        for target in local_link_targets(readme)
    }
    unlisted = [path for path in rfc_files if path not in linked]
    if unlisted:
        fail(
            f"RFC files missing from {RFC_README}: {unlisted}; "
            "list active RFCs in the active table and archived RFCs in the historical table"
        )

    table_numbers: dict[str, int] = {}
    entries: list[tuple[str, bool]] = []
    for heading, lines in rfc_sections(readme):
        preamble = "\n".join(line for line in lines if not line.lstrip().startswith("|"))
        historical = bool(HISTORICAL_SECTION.search(heading) or HISTORICAL_SECTION.search(preamble))
        table_started = False
        status_index: int | None = None
        for line in lines:
            stripped = line.strip()
            if not stripped.startswith("|"):
                table_started = False
                status_index = None
                continue
            cells = [cell.strip() for cell in stripped.strip("|").split("|")]
            if not table_started:
                table_started = True
                status_index = next(
                    (index for index, cell in enumerate(cells) if STATUS_HEADER.match(cell)),
                    None,
                )
                continue
            if all(SEPARATOR_CELL.fullmatch(cell) for cell in cells):
                continue
            for cell in cells:
                for target in local_link_targets(cell):
                    resolved = posixpath.normpath(posixpath.join("docs/rfcs", target))
                    match = RFC_FILE.match(resolved)
                    if not match:
                        continue
                    number = match.group(1)
                    table_numbers[number] = table_numbers.get(number, 0) + 1
                    status = cells[status_index] if status_index is not None and status_index < len(cells) else ""
                    entries.append((resolved, historical or bool(IMPLEMENTED.search(status))))

    repeated = sorted(number for number, count in table_numbers.items() if count > 1)
    if repeated:
        fail(f"{RFC_README} tables list duplicate RFC numbers: {repeated}; keep one table row per RFC")

    misplaced_active = sorted(
        path for path, historical in entries if historical and not path.startswith(RFC_ARCHIVE_PREFIX)
    )
    if misplaced_active:
        fail(
            f"active RFCs must be listed in the active table, not the historical table: {misplaced_active}; "
            "move frozen RFCs under docs/rfcs/archive/ and keep active RFCs in docs/rfcs/"
        )
    misplaced_archived = sorted(
        path for path, historical in entries if not historical and path.startswith(RFC_ARCHIVE_PREFIX)
    )
    if misplaced_archived:
        fail(
            f"archived RFCs must be listed in the historical table: {misplaced_archived}; "
            "move them to the active table or out of docs/rfcs/archive/"
        )

    llms_targets = {posixpath.normpath(target) for target in local_link_targets(read("llms.txt"))}
    active_missing = sorted(path for path in active_files if path not in llms_targets)
    if active_missing:
        fail(f"active RFCs missing from llms.txt: {active_missing}; add them to llms.txt")
    archived_leaked = sorted(path for path in archived_files if path in llms_targets)
    if archived_leaked:
        fail(
            f"archived/frozen RFCs must not be linked from llms.txt: {archived_leaked}; "
            "remove them from llms.txt"
        )
    stats["rfcs"] = len(rfc_files)


def check_agents_paths(stats: dict[str, int]) -> None:
    content = re.sub(r"```[\s\S]*?```", "", read("AGENTS.md"))
    checked = 0
    for match in re.finditer(r"`([^`]*)`", content):
        candidate = match.group(1).strip()
        if "/" not in candidate or candidate.startswith(("/", "../")):
            continue
        if candidate.startswith((".agenthub/", ".worktrees/")) or re.search(r"[*?<>@\s]", candidate):
            continue
        for path in expand_braces(re.sub(r"^\./", "", candidate)):
            if not exists(path):
                fail(f"AGENTS.md references missing path: {path}; update or remove the stale reference")
            checked += 1
    stats["agents_paths"] = checked


def check_doc_path_tokens(stats: dict[str, int]) -> None:
    """Every backticked repo path in tracked docs must exist.

    This catches docs that keep pointing at verifier scripts, workflows or
    source paths after they were deleted or renamed in a parallel refactor.
    """
    checked = 0
    for document in tracked_docs():
        content = re.sub(r"```[\s\S]*?```", "", read(document))
        document_dir = os.path.dirname(document)
        for match in re.finditer(r"`([^`\n]+)`", content):
            token = match.group(1).strip()
            if "/" not in token or not token.startswith(PATH_TOKEN_PREFIXES):
                continue
            if PATH_TOKEN_SKIP.search(token) or re.search(r"\.[A-Z]", token):
                continue
            candidate = token.rstrip(".")
            for path in expand_braces(candidate):
                if exists(path) or os.path.exists(os.path.normpath(os.path.join(repo_path(document_dir), path))):
                    checked += 1
                    continue
                fail(f"{document} references missing path: {path}; update or remove the stale path token")
    stats["doc_paths"] = checked


def check_verifier_map(stats: dict[str, int]) -> None:
    if not exists(VERIFIER_MAP):
        fail(f"{VERIFIER_MAP} is missing; it is the rule-to-verifier SSOT")
    if VERIFIER_MAP not in read("AGENTS.md"):
        fail(f"AGENTS.md must point to {VERIFIER_MAP}")
    checked = 0
    for line in read(VERIFIER_MAP).splitlines():
        cells = line.split("|")
        if len(cells) < 5:
            continue
        for reference in re.findall(r"`([^`]+)`", cells[2]):
            for path in expand_braces(reference.strip()):
                if not exists(path):
                    fail(f"{VERIFIER_MAP} references missing path: {path}")
                checked += 1
    if not checked:
        fail(f"{VERIFIER_MAP} lists no verifier scripts")
    stats["verifier_scripts"] = checked


def check_links(stats: dict[str, int]) -> None:
    root_prefix = ROOT.rstrip("/\\") + os.sep
    for document in tracked_docs():
        document_dir = os.path.dirname(document)
        for target in LINK.findall(read(document)):
            target = target.strip()
            if not target or target.startswith(("#", "<")) or re.match(r"^[a-z]+://", target) or target.startswith("mailto:"):
                continue
            path_part = target.split("#", 1)[0]
            if not path_part:
                continue
            resolved = os.path.normpath(os.path.join(ROOT, document_dir, path_part))
            if not resolved.startswith(root_prefix):
                fail(f"{document} links outside the standalone repository: {target}")
            if not os.path.exists(resolved):
                fail(f"{document} links to a missing target: {target}")


def github_slug(text: str) -> str:
    text = INLINE_CODE.sub(r"\1", text)
    text = INLINE_LINK.sub(r"\1", text)
    text = text.strip().lower()
    text = SLUG_STRIP.sub("", text)
    return WHITESPACE.sub("-", text).strip("-")


def document_anchors(content: str) -> set[str]:
    anchors = set(EXPLICIT_ANCHOR.findall(content))
    for line in content.splitlines():
        heading = MD_HEADING.match(line)
        if heading:
            anchors.add(github_slug(heading.group(1)))
    return anchors


def check_heading_anchors(stats: dict[str, int]) -> None:
    """Relative links with a #fragment must resolve to a heading or explicit anchor."""
    from urllib.parse import unquote

    cache: dict[str, set[str]] = {}
    checked = 0
    for document in tracked_docs():
        document_dir = os.path.dirname(document)
        for raw in LINK.findall(read(document)):
            target = raw.strip()
            if "#" not in target or target.startswith("<") or re.match(r"^[a-z]+://", target) or target.startswith("mailto:"):
                continue
            path_part, fragment = target.split("#", 1)
            fragment = unquote(fragment).strip()
            if not fragment:
                continue
            if path_part:
                resolved = os.path.normpath(os.path.join(ROOT, document_dir, path_part))
                target_doc = os.path.relpath(resolved, ROOT).replace(os.sep, "/")
            else:
                target_doc = document
            if target_doc not in cache:
                if not exists(target_doc):
                    continue
                cache[target_doc] = document_anchors(read(target_doc))
            anchors = cache[target_doc]
            if fragment in anchors or fragment.lower() in anchors:
                checked += 1
                continue
            fail(
                f"{document} links to missing anchor #{fragment} in {target_doc}; "
                "update the heading or link to the current anchor"
            )
    stats["anchors"] = checked


def check_agents_references(stats: dict[str, int]) -> None:
    for document in tracked_docs():
        if document == "AGENTS.md":
            continue
        content = re.sub(r"```[\s\S]*?```", "", read(document))
        for number, line in enumerate(content.splitlines(), start=1):
            if SECTION_REFERENCE.search(line):
                fail(f"{document}:{number} references AGENTS.md by section number; use the topic name")


def check_size_budget(stats: dict[str, int]) -> None:
    for document in tracked_docs():
        limit = MAX_AGENTS_LINES if document == "AGENTS.md" else MAX_DOC_LINES
        count = line_count(document)
        if count > limit:
            fail(f"{document} has {count} lines; the limit is {limit} (move detail into docs/ or references)")


CHECKS = (
    check_root_rule_surface,
    check_readme_entrypoints,
    check_llms_index,
    check_contract_routing_headers,
    check_readme_contracts,
    check_rfc_registry,
    check_agents_paths,
    check_doc_path_tokens,
    check_verifier_map,
    check_links,
    check_heading_anchors,
    check_agents_references,
    check_size_budget,
)


def run_self_test() -> None:
    global ROOT
    import tempfile

    original = ROOT
    index = {path: "# Guide\n" for path in LLMS_ENTRYPOINTS}
    index["llms.txt"] = "".join(f"- [Guide]({path})\n" for path in LLMS_ENTRYPOINTS)
    cases = (
        ("missing-index", {}, check_llms_index, "must exist and be tracked"),
        ("missing-contract", {**index, "docs/reference/api.md": "# API\n"}, check_llms_index, "docs/reference/api.md"),
        ("missing-user-guide", {**index, "docs/user/guide.md": "# Guide\n"}, check_llms_index, "docs/user/guide.md"),
        ("broken-index-link", {"llms.txt": "[API](docs/gone.md)\n"}, check_llms_index, "tracked documents"),
        ("missing-routing-header", {"docs/reference/api.md": "# API\n\nBody.\n"}, check_contract_routing_headers, "routing header"),
        ("missing-user-routing-header", {"docs/user/guide.md": "# Guide\n\nBody.\n"}, check_contract_routing_headers, "routing header"),
        ("missing-concept-routing-header", {"docs/concepts/glossary.md": "# Glossary\n\nBody.\n"}, check_contract_routing_headers, "routing header"),
        ("missing-concept-in-index", {**index, "docs/concepts/glossary.md": "> 何时读：术语\n"}, check_llms_index, "docs/concepts/glossary.md"),
        ("orphan-contract-doc", {"docs/README.md": "# Docs\n", "docs/reference/api.md": "# API\n"}, check_readme_contracts, "docs/reference/api.md"),
        (
            "rfc-unlisted",
            {
                "docs/rfcs/README.md": "# RFCs\n\n## Active\n\n| Doc | Status | Scope |\n|---|---|---|\n| [RFC-008](008-x.md) | Draft | x |\n",
                "docs/rfcs/008-x.md": "# RFC-008\n",
                "docs/rfcs/009-new.md": "# RFC-009\n",
                "llms.txt": "- [RFC-008](docs/rfcs/008-x.md)\n",
            },
            check_rfc_registry,
            "009-new.md",
        ),
        (
            "rfc-duplicate-file",
            {
                "docs/rfcs/README.md": "# RFCs\n",
                "docs/rfcs/009-first.md": "# RFC-009\n",
                "docs/rfcs/009-second.md": "# RFC-009\n",
                "llms.txt": "# AgentHub\n",
            },
            check_rfc_registry,
            "duplicate RFC number",
        ),
        (
            "rfc-duplicate-row",
            {
                "docs/rfcs/README.md": (
                    "# RFCs\n\n## Active\n\n| Doc | Status | Scope |\n|---|---|---|\n"
                    "| [RFC-009](009-x.md) | Draft | x |\n\n"
                    "## History\n\n| Old | Current |\n|---|---|\n| [RFC-009](009-x.md) | [arch](../architecture.md) |\n"
                ),
                "docs/rfcs/009-x.md": "# RFC-009\n",
                "llms.txt": "# AgentHub\n",
            },
            check_rfc_registry,
            "duplicate RFC numbers",
        ),
        (
            "rfc-active-missing-llms",
            {
                "docs/rfcs/README.md": (
                    "# RFCs\n\n## 方向与提案\n\n| 文档 | 状态 | 讨论范围 |\n|---|---|---|\n"
                    "| [RFC-009](009-new.md) | Draft | x |\n"
                ),
                "docs/rfcs/009-new.md": "# RFC-009\n",
                "llms.txt": "# AgentHub\n",
            },
            check_rfc_registry,
            "active RFCs missing from llms.txt",
        ),
        (
            "rfc-archived-in-llms",
            {
                "docs/rfcs/README.md": (
                    "# RFCs\n\n## 已落地的历史快照\n\n以下均为 **Implemented**。\n\n"
                    "| 历史设计 | 现行契约 |\n|---|---|\n| [RFC-001](archive/001-old.md) | [arch](../architecture.md) |\n"
                ),
                "docs/rfcs/archive/001-old.md": "# RFC-001\n",
                "llms.txt": "- [RFC-001](docs/rfcs/archive/001-old.md)\n",
            },
            check_rfc_registry,
            "must not be linked from llms.txt",
        ),
        (
            "rfc-archived-unlisted",
            {
                "docs/rfcs/README.md": (
                    "# RFCs\n\n## Active\n\n| Doc | Status | Scope |\n|---|---|---|\n"
                    "| [RFC-008](008-x.md) | Draft | x |\n"
                ),
                "docs/rfcs/008-x.md": "# RFC-008\n",
                "docs/rfcs/archive/001-old.md": "# RFC-001\n",
                "llms.txt": "- [RFC-008](docs/rfcs/008-x.md)\n",
            },
            check_rfc_registry,
            "001-old.md",
        ),
        (
            "rfc-duplicate-number-across-archive",
            {
                "docs/rfcs/README.md": (
                    "# RFCs\n\n## Active\n\n| Doc | Status | Scope |\n|---|---|---|\n"
                    "| [RFC-009](009-new.md) | Draft | x |\n\n"
                    "## 已落地的历史快照\n\n以下均为 **Implemented**。\n\n"
                    "| 历史设计 | 现行契约 |\n|---|---|\n"
                    "| [RFC-009](archive/009-old.md) | [arch](../architecture.md) |\n"
                ),
                "docs/rfcs/009-new.md": "# RFC-009\n",
                "docs/rfcs/archive/009-old.md": "# RFC-009\n",
                "llms.txt": "- [RFC-009](docs/rfcs/009-new.md)\n",
            },
            check_rfc_registry,
            "duplicate RFC number",
        ),
        (
            "rfc-archived-in-active-table",
            {
                "docs/rfcs/README.md": (
                    "# RFCs\n\n## Active\n\n| Doc | Status | Scope |\n|---|---|---|\n"
                    "| [RFC-001](archive/001-old.md) | Archived | x |\n"
                ),
                "docs/rfcs/archive/001-old.md": "# RFC-001\n",
                "llms.txt": "# AgentHub\n",
            },
            check_rfc_registry,
            "archived RFCs must be listed in the historical table",
        ),
        (
            "rfc-active-in-history-table",
            {
                "docs/rfcs/README.md": (
                    "# RFCs\n\n## 已落地的历史快照\n\n以下均为 **Implemented**。\n\n"
                    "| 历史设计 | 现行契约 |\n|---|---|\n| [RFC-009](009-new.md) | [arch](../architecture.md) |\n"
                ),
                "docs/rfcs/009-new.md": "# RFC-009\n",
                "llms.txt": "- [RFC-009](docs/rfcs/009-new.md)\n",
            },
            check_rfc_registry,
            "active RFCs must be listed in the active table",
        ),
        ("root-rule-file", {"CLAUDE.md": "# duplicate rules\n"}, check_root_rule_surface, "must not exist"),
        ("readme-entrypoint", {"README.md": "# no entry points\n"}, check_readme_entrypoints, "entry point"),
        ("broken-link", {"README.md": "[missing](docs/gone.md)\n"}, check_links, "missing target"),
        (
            "broken-anchor",
            {"README.md": "[arch](docs/a.md#missing)\n", "docs/a.md": "# Guide\n\n## Present\n"},
            check_heading_anchors,
            "missing anchor",
        ),
        ("missing-doc-path", {"README.md": "see `scripts/verify/gone.py`\n"}, check_doc_path_tokens, "missing path"),
        ("missing-engine-path", {"README.md": "see `engine/gone.go`\n"}, check_doc_path_tokens, "missing path: engine/gone.go"),
        ("missing-shell-path", {"README.md": "see `shell/gone.go`\n"}, check_doc_path_tokens, "missing path: shell/gone.go"),
        ("missing-ui-path", {"README.md": "see `ui/gone.tsx`\n"}, check_doc_path_tokens, "missing path: ui/gone.tsx"),
        ("out-of-repo-link", {"README.md": "[sibling](../outside.md)\n"}, check_links, "outside the standalone"),
        ("numbered-reference", {"README.md": "rules: AGENTS.md §6\n"}, check_agents_references, "topic name"),
        ("size-budget", {"AGENTS.md": "line\n" * (MAX_AGENTS_LINES + 1)}, check_size_budget, "limit is"),
        ("verifier-map", {"AGENTS.md": "# no map pointer\n"}, check_verifier_map, "missing"),
    )
    try:
        for label, files, check, expected in cases:
            with tempfile.TemporaryDirectory(prefix="agenthub-doc-ssot-") as fixture:
                ROOT = fixture
                subprocess.run(["git", "init", "-q", fixture], check=True, capture_output=True)
                for relative, content in files.items():
                    target = os.path.join(fixture, *relative.split("/"))
                    os.makedirs(os.path.dirname(target), exist_ok=True)
                    with open(target, "w", encoding="utf-8", newline="\n") as handle:
                        handle.write(content)
                subprocess.run(["git", "-C", fixture, "add", "-A"], check=True, capture_output=True)
                try:
                    check({})
                except RuntimeError as exc:
                    if expected not in str(exc):
                        raise AssertionError(f"{label}: failed for the wrong reason: {exc}") from exc
                else:
                    raise AssertionError(f"{label}: not rejected")
        with tempfile.TemporaryDirectory(prefix="agenthub-doc-ssot-") as fixture:
            ROOT = fixture
            subprocess.run(["git", "init", "-q", fixture], check=True, capture_output=True)
            files = {
                "docs/rfcs/README.md": (
                    "# RFCs\n\n## 方向与提案\n\n| 文档 | 状态 | 讨论范围 |\n|---|---|---|\n"
                    "| [RFC-008](008-x.md) | Active Direction | x |\n\n"
                    "## 已落地的历史快照\n\n以下均为 **Implemented**。\n\n"
                    "| 历史设计 | 现行契约 |\n|---|---|\n| [RFC-001](archive/001-old.md) | [arch](../architecture.md) |\n"
                ),
                "docs/rfcs/008-x.md": "# RFC-008\n",
                "docs/rfcs/archive/001-old.md": "# RFC-001\n",
                "docs/architecture/storage.md": "# Storage\n\n## 运行与物理目录写锁\n",
                "llms.txt": "- [RFC-008](docs/rfcs/008-x.md)\n",
            }
            files["docs/rfcs/README.md"] = files["docs/rfcs/README.md"].replace(
                "| [RFC-001](archive/001-old.md) | [arch](../architecture.md) |",
                "| [RFC-001](archive/001-old.md) | [arch](../architecture.md)、[lock](../architecture/storage.md#运行与物理目录写锁) |",
            )
            for relative, content in files.items():
                target = os.path.join(fixture, *relative.split("/"))
                os.makedirs(os.path.dirname(target), exist_ok=True)
                with open(target, "w", encoding="utf-8", newline="\n") as handle:
                    handle.write(content)
            subprocess.run(["git", "-C", fixture, "add", "-A"], check=True, capture_output=True)
            try:
                check_rfc_registry({})
                check_heading_anchors({})
            except RuntimeError as exc:
                raise AssertionError(f"valid-archive-layout: rejected: {exc}") from exc
    finally:
        ROOT = original
    print(f"doc SSOT self-test ok ({len(cases)} negative cases, 1 positive case)")


def main() -> int:
    argv = sys.argv[1:]
    if "--self-test" in argv:
        run_self_test()
        return 0
    verbose = "--verbose" in argv or "-v" in argv
    stats: dict[str, int] = {}
    for check in CHECKS:
        check(stats)
    if verbose:
        print(f"AGENTS.md path check ok ({stats['agents_paths']} paths)")
        print(f"doc path check ok ({stats['doc_paths']} paths)")
        print(f"contract routing header check ok ({stats['contracts']} contracts)")
        print(f"README contract link check ok ({stats['readme_contracts']} contracts)")
        print(f"RFC registry check ok ({stats['rfcs']} rfcs)")
        print(f"verifier-map check ok ({stats['verifier_scripts']} script paths)")
        print(f"heading anchor check ok ({stats['anchors']} anchors)")
    print(
        f"doc SSOT ok (agents={stats['agents_paths']} paths, "
        f"docs={stats['doc_paths']} paths, "
        f"contracts={stats['contracts']}, "
        f"rfcs={stats['rfcs']}, "
        f"anchors={stats['anchors']}, "
        f"verifiers={stats['verifier_scripts']} scripts)"
    )
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as exc:  # noqa: BLE001 - fail closed
        print(f"ERROR: {exc}", file=sys.stderr)
        sys.exit(1)
