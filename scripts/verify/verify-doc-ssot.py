#!/usr/bin/env python3
"""AgentHub documentation SSOT gate.

Enforces the documentation invariants stated in AGENTS.md:

- AGENTS.md is the only root rule surface and stays within 80 lines;
- README.md links the developer entry points and llms.txt indexes tracked contracts;
- living contracts and user guides under docs/user/, docs/architecture/, and docs/reference/ declare a one-line
  routing header ('> 何时读：...' or '> When to read: ...');
- paths named in AGENTS.md exist;
- backticked repo paths in tracked docs exist on disk;
- docs/governance/verifier-map.md is owned by AGENTS.md and points at real scripts;
- relative links in tracked docs resolve and stay inside this repository;
- AGENTS.md is referenced by topic name, not by section number;
- other tracked docs stay within 1500 lines.
"""

import os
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
CONTRACT_PREFIXES = ("docs/user/", "docs/architecture/", "docs/reference/")
ROUTING_HEADER = re.compile(r"^>\s*(?:何时读：|When to read:)\s*\S")
VERIFIER_MAP = "docs/governance/verifier-map.md"
LINK = re.compile(r"\[[^\]]+\]\(([^)]+)\)")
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
    check_agents_paths,
    check_doc_path_tokens,
    check_verifier_map,
    check_links,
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
        ("root-rule-file", {"CLAUDE.md": "# duplicate rules\n"}, check_root_rule_surface, "must not exist"),
        ("readme-entrypoint", {"README.md": "# no entry points\n"}, check_readme_entrypoints, "entry point"),
        ("broken-link", {"README.md": "[missing](docs/gone.md)\n"}, check_links, "missing target"),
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
    finally:
        ROOT = original
    print(f"doc SSOT self-test ok ({len(cases)} negative cases)")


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
        print(f"verifier-map check ok ({stats['verifier_scripts']} script paths)")
    print(
        f"doc SSOT ok (agents={stats['agents_paths']} paths, "
        f"docs={stats['doc_paths']} paths, "
        f"contracts={stats['contracts']}, "
        f"verifiers={stats['verifier_scripts']} scripts)"
    )
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as exc:  # noqa: BLE001 - fail closed
        print(f"ERROR: {exc}", file=sys.stderr)
        sys.exit(1)
