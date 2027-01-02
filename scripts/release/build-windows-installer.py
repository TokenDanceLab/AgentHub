#!/usr/bin/env python3
"""Build AgentHub-Setup-<version>-windows-amd64.exe from staged binaries with Inno Setup 6."""

import argparse
import hashlib
import os
import re
import shutil
import struct
import subprocess
import sys
import tempfile
import zlib
from pathlib import Path

from workbench_version import validate_version, workbench_manifest

ROOT = Path(__file__).resolve().parents[2]
ISS = ROOT / "packaging" / "windows" / "agenthub.iss"
DEFAULT_ICON = ROOT / "shell" / "icon.png"
REQUIRED_BINARIES = ("agenthub-desktop.exe", "agenthub.exe")
OPTIONAL_DOCS = (
    ("THIRD_PARTY_NOTICES.md", (Path("THIRD_PARTY_NOTICES.md"),)),
    ("UI-LICENSES.txt", (Path("engine/internal/server/ui/bundle/licenses.txt"),)),
)
ICO_SIZES = (16, 20, 24, 32, 40, 48, 64, 256)
VERSION_QUAD = re.compile(r"^(\d+)\.(\d+)\.(\d+)(?:-rc\.(\d+))?$")
PNG_SIGNATURE = b"\x89PNG\r\n\x1a\n"
ISS_REQUIRED = (
    "[Setup]",
    "[Languages]",
    "[Tasks]",
    "[Files]",
    "[Icons]",
    "[Run]",
    "[Code]",
    "AppId={{",
    "PrivilegesRequired=lowest",
    "PrivilegesRequiredOverridesAllowed=dialog",
    "DefaultDirName={autopf}\\AgentHub",
    "OutputBaseFilename=AgentHub-Setup-{#MyAppVersion}-windows-amd64",
    "agenthub-desktop.exe",
    "agenthub.exe",
    "LICENSE",
    "THIRD_PARTY_NOTICES.md",
)


def resolve_version(value: str | None) -> str:
    if value is None:
        return workbench_manifest(ROOT)["version"]
    version = value.strip()
    if version.startswith("v"):
        version = version[1:]
    return validate_version(version)


def version_quad(version: str) -> str:
    match = VERSION_QUAD.fullmatch(version)
    if not match:
        raise ValueError(f"cannot convert {version!r} to a numeric Windows file version")
    major, minor, patch, rc = match.groups()
    return f"{major}.{minor}.{patch}.{rc or 0}"


def validate_iss(path: Path) -> None:
    if not path.is_file():
        raise RuntimeError(f"missing installer script: {path}")
    text = path.read_text(encoding="utf-8-sig")
    depth = 0
    for number, raw in enumerate(text.splitlines(), start=1):
        line = raw.strip()
        if line.startswith("#if"):
            depth += 1
        elif line.startswith("#endif"):
            depth -= 1
            if depth < 0:
                raise RuntimeError(f"{path.name}:{number}: unmatched #endif")
    if depth != 0:
        raise RuntimeError(f"{path.name}: {depth} unterminated #if block(s)")
    for token in ISS_REQUIRED:
        if token not in text:
            raise RuntimeError(f"{path.name} is missing required directive or file entry: {token}")
    sections = {line.strip() for line in text.splitlines() if line.strip().startswith("[")}
    if "[UninstallDelete]" in sections:
        raise RuntimeError(f"{path.name} must not delete user data via [UninstallDelete]")


def check_windows_amd64_exe(path: Path) -> None:
    if not path.is_file():
        raise RuntimeError(f"missing staged executable: {path}")
    if path.stat().st_size == 0:
        raise RuntimeError(f"empty staged executable: {path}")
    with path.open("rb") as handle:
        dos = handle.read(64)
        if len(dos) < 64 or dos[:2] != b"MZ":
            raise RuntimeError(f"not a Windows PE executable: {path}")
        pe_offset = struct.unpack_from("<I", dos, 0x3C)[0]
        handle.seek(pe_offset)
        pe = handle.read(6)
    if len(pe) < 6 or pe[:4] != b"PE\0\0":
        raise RuntimeError(f"not a Windows PE executable: {path}")
    machine = struct.unpack_from("<H", pe, 4)[0]
    if machine != 0x8664:
        raise RuntimeError(f"expected an amd64 executable (machine 0x8664), got 0x{machine:04x}: {path}")


def collect_sources(stage: Path) -> tuple[dict[str, Path], list[str]]:
    sources: dict[str, Path] = {}
    for name in REQUIRED_BINARIES:
        candidate = stage / name
        check_windows_amd64_exe(candidate)
        sources[name] = candidate
    license_path = stage / "LICENSE"
    if not license_path.is_file():
        license_path = ROOT / "LICENSE"
    if not license_path.is_file() or license_path.stat().st_size == 0:
        raise RuntimeError("missing LICENSE file for the installer")
    sources["LICENSE"] = license_path
    notes: list[str] = []
    for name, fallbacks in OPTIONAL_DOCS:
        candidates = (stage / name, *(ROOT / fallback for fallback in fallbacks))
        found = next((item for item in candidates if item.is_file() and item.stat().st_size > 0), None)
        if found is None:
            notes.append(f"{name} not found; installer will omit it")
        else:
            sources[name] = found
    return sources, notes


def resolve_icon(icon: Path | None) -> Path | None:
    if icon is not None:
        resolved = icon.resolve()
        if not resolved.is_file():
            raise RuntimeError(f"icon file does not exist: {resolved}")
        if resolved.suffix.lower() not in (".ico", ".png"):
            raise RuntimeError(f"icon must be a .ico or .png file: {resolved}")
        return resolved
    if DEFAULT_ICON.is_file():
        return DEFAULT_ICON
    return None


def load_icon(icon: Path | None) -> tuple[bytes | None, Path | None, list[int]]:
    if icon is None:
        return None, None, []
    data = icon.read_bytes()
    if not data:
        raise RuntimeError(f"icon file is empty: {icon}")
    if icon.suffix.lower() == ".ico":
        if data[:4] != b"\x00\x00\x01\x00":
            raise RuntimeError(f"not a valid .ico file: {icon}")
        return None, icon, []
    blob, sizes = png_to_ico(data)
    return blob, None, sizes


def find_iscc() -> Path | None:
    found = shutil.which("iscc") or shutil.which("ISCC.exe")
    if found:
        return Path(found)
    if os.name != "nt":
        return None
    candidates = []
    for env_name in ("ProgramFiles(x86)", "ProgramFiles", "ProgramW6432"):
        base = os.environ.get(env_name)
        if base:
            candidates.append(Path(base) / "Inno Setup 6" / "ISCC.exe")
    local = os.environ.get("LOCALAPPDATA")
    if local:
        candidates.append(Path(local) / "Programs" / "Inno Setup 6" / "ISCC.exe")
    try:
        import winreg
    except ImportError:
        winreg = None
    if winreg is not None:
        subkeys = (
            r"SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\Inno Setup 6_is1",
            r"SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\Inno Setup 6_is1",
        )
        for root in (winreg.HKEY_LOCAL_MACHINE, winreg.HKEY_CURRENT_USER):
            for subkey in subkeys:
                try:
                    with winreg.OpenKey(root, subkey) as key:
                        location, _ = winreg.QueryValueEx(key, "InstallLocation")
                except OSError:
                    continue
                if location:
                    candidates.append(Path(location) / "ISCC.exe")
    for candidate in candidates:
        if candidate.is_file():
            return candidate
    return None


def find_chinese_isl(iscc: Path | None) -> str | None:
    if iscc is not None:
        if (iscc.parent / "Languages" / "ChineseSimplified.isl").is_file():
            return r"compiler:Languages\ChineseSimplified.isl"
    local = ISS.parent / "ChineseSimplified.isl"
    if local.is_file():
        return str(local)
    return None


def _paeth(left: int, up: int, up_left: int) -> int:
    estimate = left + up - up_left
    pa = abs(estimate - left)
    pb = abs(estimate - up)
    pc = abs(estimate - up_left)
    if pa <= pb and pa <= pc:
        return left
    return up if pb <= pc else up_left


def _unfilter(line: bytearray, prev: bytearray, filter_type: int, bpp: int) -> None:
    size = len(line)
    if filter_type == 0:
        return
    if filter_type == 1:
        for i in range(bpp, size):
            line[i] = (line[i] + line[i - bpp]) & 0xFF
    elif filter_type == 2:
        for i in range(size):
            line[i] = (line[i] + prev[i]) & 0xFF
    elif filter_type == 3:
        for i in range(size):
            left = line[i - bpp] if i >= bpp else 0
            line[i] = (line[i] + ((left + prev[i]) >> 1)) & 0xFF
    elif filter_type == 4:
        for i in range(size):
            left = line[i - bpp] if i >= bpp else 0
            up_left = prev[i - bpp] if i >= bpp else 0
            line[i] = (line[i] + _paeth(left, prev[i], up_left)) & 0xFF
    else:
        raise ValueError(f"unsupported PNG filter type {filter_type}")


def decode_png(data: bytes) -> tuple[int, int, list[list[tuple[int, int, int, int]]]]:
    if data[:8] != PNG_SIGNATURE:
        raise ValueError("not a PNG file")
    pos = 8
    width = height = color_type = 0
    idat = bytearray()
    while pos + 12 <= len(data):
        length = struct.unpack_from(">I", data, pos)[0]
        kind = data[pos + 4:pos + 8]
        payload = data[pos + 8:pos + 8 + length]
        pos += 12 + length
        if kind == b"IHDR":
            width, height, depth, color_type, compression, filtering, interlace = struct.unpack(">IIBBBBB", payload)
            if depth != 8 or color_type not in (2, 6) or compression or filtering or interlace:
                raise ValueError("unsupported PNG layout: need 8-bit non-interlaced RGB or RGBA")
        elif kind == b"IDAT":
            idat.extend(payload)
        elif kind == b"IEND":
            break
    if width <= 0 or height <= 0 or not idat:
        raise ValueError("incomplete PNG file")
    bpp = 4 if color_type == 6 else 3
    stride = width * bpp
    raw = zlib.decompress(bytes(idat))
    if len(raw) < height * (stride + 1):
        raise ValueError("truncated PNG pixel data")
    pixels = []
    prev = bytearray(stride)
    offset = 0
    for _ in range(height):
        filter_type = raw[offset]
        offset += 1
        line = bytearray(raw[offset:offset + stride])
        offset += stride
        _unfilter(line, prev, filter_type, bpp)
        row = []
        for x in range(width):
            i = x * bpp
            if bpp == 4:
                row.append((line[i], line[i + 1], line[i + 2], line[i + 3]))
            else:
                row.append((line[i], line[i + 1], line[i + 2], 255))
        pixels.append(row)
        prev = line
    return width, height, pixels


def resize_rgba(
    pixels: list[list[tuple[int, int, int, int]]], src_width: int, src_height: int, dst_width: int, dst_height: int
) -> list[list[tuple[int, int, int, int]]]:
    if src_width == dst_width and src_height == dst_height:
        return pixels
    resized = []
    for y in range(dst_height):
        y0 = y * src_height // dst_height
        y1 = max(y0 + 1, (y + 1) * src_height // dst_height)
        row = []
        for x in range(dst_width):
            x0 = x * src_width // dst_width
            x1 = max(x0 + 1, (x + 1) * src_width // dst_width)
            red = green = blue = alpha = count = 0
            for sy in range(y0, y1):
                source_row = pixels[sy]
                for sx in range(x0, x1):
                    red_channel, green_channel, blue_channel, alpha_channel = source_row[sx]
                    red += red_channel * alpha_channel
                    green += green_channel * alpha_channel
                    blue += blue_channel * alpha_channel
                    alpha += alpha_channel
                    count += 1
            if alpha == 0:
                row.append((0, 0, 0, 0))
            else:
                row.append((red // alpha, green // alpha, blue // alpha, alpha // count))
        resized.append(row)
    return resized


def dib_entry(pixels: list[list[tuple[int, int, int, int]]], size: int) -> bytes:
    header = struct.pack("<IiiHHIIiiII", 40, size, size * 2, 1, 32, 0, size * size * 4, 0, 0, 0, 0)
    xor_bitmap = bytearray()
    for y in range(size - 1, -1, -1):
        for red, green, blue, alpha in pixels[y]:
            xor_bitmap += bytes((blue, green, red, alpha))
    mask_stride = ((size + 31) // 32) * 4
    and_mask = bytearray()
    for y in range(size - 1, -1, -1):
        row = bytearray(mask_stride)
        for x in range(size):
            if pixels[y][x][3] == 0:
                row[x // 8] |= 0x80 >> (x % 8)
        and_mask += row
    return header + bytes(xor_bitmap) + bytes(and_mask)


def png_to_ico(data: bytes) -> tuple[bytes, list[int]]:
    width, height, pixels = decode_png(data)
    if width != height:
        raise ValueError(f"icon PNG must be square, got {width}x{height}")
    sizes = [size for size in ICO_SIZES if size <= width] or [width]
    entries = [(size, dib_entry(resize_rgba(pixels, width, height, size, size), size)) for size in sizes]
    header = struct.pack("<HHH", 0, 1, len(entries))
    directory = bytearray()
    payload = bytearray()
    offset = 6 + 16 * len(entries)
    for size, blob in entries:
        dim = 0 if size >= 256 else size
        directory += struct.pack("<BBBBHHII", dim, dim, 0, 0, 1, 32, len(blob), offset)
        payload += blob
        offset += len(blob)
    return header + bytes(directory) + bytes(payload), sizes


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--version", default=None, help="workbench version (default: ui/package.json)")
    parser.add_argument(
        "--stage-dir",
        type=Path,
        default=ROOT / "dist",
        help="directory containing the built agenthub-desktop.exe and agenthub.exe",
    )
    parser.add_argument(
        "--output-dir",
        type=Path,
        default=ROOT / "dist",
        help="directory that receives AgentHub-Setup-<version>-windows-amd64.exe",
    )
    parser.add_argument(
        "--icon",
        type=Path,
        default=None,
        help="optional .ico or .png used for Setup and shortcuts (default: shell/icon.png)",
    )
    parser.add_argument(
        "--dry-run",
        action="store_true",
        help="validate version, installer script and staged files without running ISCC.exe",
    )
    args = parser.parse_args()
    try:
        version = resolve_version(args.version)
        validate_iss(ISS)
        stage = args.stage_dir.resolve()
        if not stage.is_dir():
            raise RuntimeError(f"stage directory does not exist: {stage}")
        sources, notes = collect_sources(stage)
        icon_path = resolve_icon(args.icon)
        icon_blob, icon_direct, icon_sizes = load_icon(icon_path)
        iscc = find_iscc()
        chinese_isl = find_chinese_isl(iscc)
        output_dir = args.output_dir.resolve()
        installer = output_dir / f"AgentHub-Setup-{version}-windows-amd64.exe"
        if icon_blob is not None:
            icon_summary = f"{icon_path} -> ico {list(icon_sizes)}"
        elif icon_direct is not None:
            icon_summary = f"{icon_path} (as-is)"
        else:
            icon_summary = "none (default Inno Setup icon)"
        if args.dry_run:
            print(f"Dry run: AgentHub {version} Windows installer")
            print(f"  script: {ISS} (validated)")
            for name, source in sources.items():
                print(f"  source: {name} <- {source}")
            for note in notes:
                print(f"  note: {note}")
            print(f"  icon: {icon_summary}")
            print(f"  languages: english{', chinesesimplified' if chinese_isl else ''}")
            print(f"  output: {installer}")
            if iscc is None:
                print("  iscc: not found (dry run only); install with: winget install JRSoftware.InnoSetup")
            else:
                print(f"  iscc: {iscc}")
            return 0
        if iscc is None:
            raise RuntimeError(
                "ISCC.exe not found; install Inno Setup 6 with `winget install JRSoftware.InnoSetup` and re-run"
            )
        output_dir.mkdir(parents=True, exist_ok=True)
        with tempfile.TemporaryDirectory(prefix="agenthub-setup-") as temp:
            work = Path(temp)
            for name, source in sources.items():
                shutil.copyfile(source, work / name)
            defines = {
                "MyAppVersion": version,
                "MyVersionQuad": version_quad(version),
                "MySourceDir": str(work),
                "MyOutputDir": str(output_dir),
            }
            if icon_blob is not None:
                ico_path = work / "agenthub.ico"
                ico_path.write_bytes(icon_blob)
                defines["MyIconFile"] = str(ico_path)
            elif icon_direct is not None:
                defines["MyIconFile"] = str(icon_direct)
            if chinese_isl:
                defines["MyChineseIsl"] = chinese_isl
            command = [str(iscc), *(f"/D{key}={value}" for key, value in defines.items()), str(ISS)]
            print(f"Running {iscc} for AgentHub {version}")
            result = subprocess.run(command, check=False)
            if result.returncode != 0:
                raise RuntimeError(f"ISCC exited with code {result.returncode}")
        if not installer.is_file() or installer.stat().st_size == 0:
            raise RuntimeError(f"ISCC finished without producing {installer}")
        digest = hashlib.sha256()
        with installer.open("rb") as handle:
            for chunk in iter(lambda: handle.read(1024 * 1024), b""):
                digest.update(chunk)
        print(f"Built {installer}")
        print(f"Size {installer.stat().st_size / (1024 * 1024):.1f} MB")
        print(f"SHA-256 {digest.hexdigest()}")
        return 0
    except (OSError, RuntimeError, ValueError, subprocess.SubprocessError) as exc:
        sys.exit(f"error: {exc}")


if __name__ == "__main__":
    sys.exit(main())
