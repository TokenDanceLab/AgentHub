#!/usr/bin/env python3
"""Build and smoke-test one native AgentHub release after pnpm --dir ui run bundle."""

import argparse
import os
import platform
import re
import shutil
import signal
import subprocess
import sys
import tarfile
import tempfile
import threading
import zipfile
from contextlib import closing
from http.client import HTTPConnection
from pathlib import Path

from workbench_version import workbench_manifest

ROOT = Path(__file__).resolve().parents[2]
BUNDLE = ROOT / "engine/internal/server/ui/bundle"
TARGETS = {"windows-amd64": ".zip", "linux-amd64": ".tar.gz"}
LAUNCHERS = {
    "Desktop Demo.cmd": '"%~dp0agenthub-desktop.exe" --demo',
    "Browser Demo.cmd": '"%~dp0agenthub.exe" demo',
}


def check_embed_inputs(ui):
    # Go embeds all:ui, including dotfiles outside the Vite output directory.
    fixed = {"dist/index.html", "bundle/index.html", "bundle/licenses.txt"}
    asset = re.compile(r"bundle/assets/[\w.-]+-[\w-]{8}\.(js|css|svg|woff2)")
    for path in ui.rglob("*"):
        name = path.relative_to(ui).as_posix()
        if path.is_symlink() or (path.is_file() and name not in fixed and not asset.fullmatch(name)):
            raise RuntimeError(f"unexpected embedded UI file: {name}")


def build(stage, tag, target):
    system, arch = target.split("-")
    env = os.environ | {"GOOS": system, "GOARCH": arch, "CGO_ENABLED": "0", "GOWORK": "off"}
    cli = "agenthub.exe" if system == "windows" else "agenthub"
    go = ["go", "build", "-trimpath", "-mod=readonly", "-o"]
    subprocess.run(
        [*go, stage / cli, "-ldflags", f"-X main.version={tag}", "./cmd/agenthub"],
        cwd=ROOT / "engine", env=env, check=True,
    )
    if system == "windows":
        subprocess.run([*go, stage / "agenthub-desktop.exe", "."], cwd=ROOT / "shell", env=env, check=True)
    return cli


def write_archive(stage, archive, name, tag, target):
    windows = target == "windows-amd64"
    start = "Desktop Demo.cmd (WebView2) / Browser Demo.cmd" if windows else "./agenthub demo"
    readme = f"""AgentHub {tag}  |  {target}

Offline demo  /  离线演示
{start}

Extract the entire archive. Install Git 2.40+ and make sure git is on PATH.
The demo uses a temporary repository and a scripted run. No account or model is needed.
Review the requested changes before approving them. The optional go-test check needs Go 1.22+.
To stop the browser demo, press Ctrl+C in the terminal.

完整解压后运行上面的入口。请安装 Git 2.40+，确保终端能找到 git 命令。
演示在临时仓库中运行预设脚本，无需账号或模型。请查看改动后再批准。
如需运行 go-test 检查，请安装 Go 1.22+。浏览器演示结束后，在终端按 Ctrl+C 退出。
"""
    (stage / "README.txt").write_text(readme, encoding="utf-8")
    common = ("LICENSE", "UI-LICENSES.txt", "README.txt")
    if windows:
        for launcher, call in LAUNCHERS.items():
            command = f"@echo off\nsetlocal DisableDelayedExpansion\n{call}\nif errorlevel 1 (\n  pause\n  exit /b 1\n)\n"
            (stage / launcher).write_text(command, encoding="ascii", newline="\r\n")
        with zipfile.ZipFile(archive, "x", zipfile.ZIP_DEFLATED) as package:
            for file in (*common, *LAUNCHERS, "agenthub.exe", "agenthub-desktop.exe"):
                package.write(stage / file, f"{name}/{file}")
    else:
        with tarfile.open(archive, "x:gz") as package:
            for file in (*common, "agenthub"):
                # Do not record the build user's name, group or local file permissions.
                info = tarfile.TarInfo(f"{name}/{file}")
                stat = (stage / file).stat()
                info.size, info.mtime = stat.st_size, int(stat.st_mtime)
                info.mode = 0o755 if file == "agenthub" else 0o644
                with (stage / file).open("rb") as source:
                    package.addfile(info, source)


def verify_ui(port, bundle):
    # Talk directly to this demo. Never log the one-time URL or follow redirects.
    with closing(HTTPConnection("127.0.0.1", port, timeout=5)) as client:
        def check(path):
            expected = (bundle / (path.lstrip("/") or "index.html")).read_bytes()
            client.request("GET", path)
            with client.getresponse() as response:
                if response.status != 200 or not expected or response.read(len(expected) + 1) != expected:
                    raise RuntimeError(f"embedded UI mismatch at {path}")
            return expected

        page = check("/").decode("utf-8")
        assets = re.findall(r'(?:src|href)="(/assets/[\w.-]+)"', page)
        if not all(any(asset.endswith(ext) for asset in assets) for ext in (".js", ".css")):
            raise RuntimeError("missing JS or CSS entry in the embedded UI")
        for path in assets:
            check(path)
        check("/licenses.txt")


def smoke_test(cli, tag, temp):
    version = subprocess.check_output([cli, "version"], cwd=cli.parent, timeout=15)
    if version.strip() != f"agenthub {tag}".encode():
        raise RuntimeError("packaged CLI version mismatch")
    windows = os.name == "nt"
    if windows:
        import ctypes

        # Detached Windows runners need a shared console to signal only the demo's process group.
        kernel = ctypes.windll.kernel32
        if not kernel.GetConsoleCP() and not kernel.AllocConsole():
            raise ctypes.WinError()
    flags = subprocess.CREATE_NEW_PROCESS_GROUP if windows else 0
    env = os.environ | dict.fromkeys(("TEMP", "TMP", "TMPDIR"), str(temp))
    with subprocess.Popen(
        [cli, "demo", "--print-only"], cwd=cli.parent, env=env, stdout=subprocess.PIPE, creationflags=flags,
    ) as demo:
        # Bound startup even if the CLI stops producing output before announcing its port.
        deadline = threading.Timer(60, demo.kill)
        deadline.start()
        try:
            for line in demo.stdout:
                match = re.fullmatch(rb"agenthub listening on http://127\.0\.0\.1:([0-9]+)", line.strip())
                if match:
                    verify_ui(int(match[1]), BUNDLE)
                    demo.send_signal(signal.CTRL_BREAK_EVENT if windows else signal.SIGINT)
                    if demo.wait(timeout=10) != 0:
                        raise RuntimeError("demo did not exit cleanly")
                    return
            raise RuntimeError("demo did not announce a loopback address")
        finally:
            deadline.cancel()
            if demo.poll() is None:
                demo.kill()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tag", required=True)
    parser.add_argument("--target", required=True, choices=TARGETS)
    parser.add_argument("--out", required=True, type=Path)
    args = parser.parse_args()
    try:
        expected = "v" + workbench_manifest(ROOT)["version"]
    except (ValueError, OSError) as exc:
        parser.error(str(exc))
    if args.tag != expected:
        parser.error(f"workbench expects tag {expected}")
    if platform.machine().lower() not in ("amd64", "x86_64") or args.target != platform.system().lower() + "-amd64":
        parser.error("build on the requested native platform")
    out = args.out.resolve()
    name = f"agenthub-{args.tag[1:]}-{args.target}"
    destination = out / (name + TARGETS[args.target])
    if out == ROOT or (out.exists() and not out.is_dir()) or destination.exists():
        parser.error("choose a separate output directory without an existing release of the same name")

    check_embed_inputs(BUNDLE.parent)
    with tempfile.TemporaryDirectory() as work:
        stage = Path(work)
        for source, filename in ((ROOT / "LICENSE", "LICENSE"), (BUNDLE / "licenses.txt", "UI-LICENSES.txt")):
            if not source.stat().st_size:
                raise RuntimeError(f"empty {filename}")
            shutil.copyfile(source, stage / filename)
        cli = build(stage, args.tag, args.target)
        archive = stage / destination.name
        write_archive(stage, archive, name, args.tag, args.target)
        shutil.unpack_archive(archive, stage / "unpacked")
        smoke_test(stage / "unpacked" / name / cli, args.tag, stage)
        out.mkdir(parents=True, exist_ok=True)
        with archive.open("rb") as source, destination.open("xb") as output:
            shutil.copyfileobj(source, output)
    print(f"Verified {destination.name} (version, demo, embedded UI, shutdown)")


if __name__ == "__main__":
    try:
        main()
    except (OSError, RuntimeError, subprocess.SubprocessError) as exc:
        sys.exit(f"error: {exc}")
