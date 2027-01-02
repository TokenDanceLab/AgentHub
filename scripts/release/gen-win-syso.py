#!/usr/bin/env python3
"""Generate crisp antialiased AgentHub icon PNG and Windows COFF (.syso) icon/version/manifest resource.

Uses Python standard library only so builds stay reproducible on Windows and Linux without windres.
"""
from __future__ import annotations

import argparse
import re
import struct
import zlib
from pathlib import Path

from workbench_version import workbench_manifest

ROOT = Path(__file__).resolve().parents[2]
DEFAULT_PNG = ROOT / "shell" / "icon.png"
DEFAULT_SYSO = ROOT / "shell" / "resource_windows_amd64.syso"

BG_RGB = (0x00, 0x71, 0xBC)
FG_RGB = (0xFF, 0xFF, 0xFF)
# Geometry matching docs/assets/agenthub-product-icon-rounded.svg (160x160 viewBox)
BARS = (
    (39.0, 20.0, 20.0, 80.0, 10.0),
    (70.0, 40.0, 20.0, 80.0, 10.0),
    (101.0, 60.0, 20.0, 80.0, 10.0),
)


def _in_round_rect(x: float, y: float, rx0: float, ry0: float, w: float, h: float, r: float) -> bool:
    if x < rx0 or x > rx0 + w or y < ry0 or y > ry0 + h:
        return False
    cx = min(max(x, rx0 + r), rx0 + w - r)
    cy = min(max(y, ry0 + r), ry0 + h - r)
    dx = x - cx
    dy = y - cy
    return dx * dx + dy * dy <= r * r


def render_icon_png(size: int) -> bytes:
    """Render an RGBA PNG of the AgentHub rounded icon with 4x4 supersampling (no iCCP chunk)."""
    ss = 4
    scale = 160.0 / size
    step = scale / ss
    half = step * 0.5
    inv_samples = 1.0 / (ss * ss)
    rows = bytearray()

    for py in range(size):
        rows.append(0)  # PNG filter type None
        base_y = py * scale
        for px in range(size):
            base_x = px * scale
            bg_hits = 0
            fg_hits = 0
            for sy in range(ss):
                y = base_y + sy * step + half
                for sx in range(ss):
                    x = base_x + sx * step + half
                    if _in_round_rect(x, y, 0.0, 0.0, 160.0, 160.0, 32.0):
                        bg_hits += 1
                        if any(_in_round_rect(x, y, *bar) for bar in BARS):
                            fg_hits += 1
            if bg_hits == 0:
                rows.extend((0, 0, 0, 0))
            else:
                alpha = int(round(255.0 * bg_hits * inv_samples))
                t = fg_hits / bg_hits
                r = int(round(BG_RGB[0] * (1.0 - t) + FG_RGB[0] * t))
                g = int(round(BG_RGB[1] * (1.0 - t) + FG_RGB[1] * t))
                b = int(round(BG_RGB[2] * (1.0 - t) + FG_RGB[2] * t))
                rows.extend((r, g, b, alpha))

    def chunk(tag: bytes, data: bytes) -> bytes:
        crc = zlib.crc32(tag + data) & 0xFFFFFFFF
        return struct.pack(">I", len(data)) + tag + data + struct.pack(">I", crc)

    ihdr = struct.pack(">IIBBBBB", size, size, 8, 6, 0, 0, 0)
    idat = zlib.compress(bytes(rows), level=9)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", ihdr) + chunk(b"IDAT", idat) + chunk(b"IEND", b"")


def _parse_version_tuple(version: str) -> tuple[int, int, int, int]:
    m = re.match(r"^(\d+)\.(\d+)\.(\d+)(?:-rc\.(\d+))?", version.lstrip("v"))
    if not m:
        return (0, 1, 0, 0)
    return (int(m.group(1)), int(m.group(2)), int(m.group(3)), int(m.group(4) or 0))


def _align4(buf: bytearray) -> None:
    rem = len(buf) & 3
    if rem:
        buf.extend(b"\x00" * (4 - rem))


def _ver_node(key: str, val_type: int, value: bytes = b"", children: list[bytes] | None = None, val_len_override: int | None = None) -> bytes:
    buf = bytearray()
    key_u16 = (key + "\x00").encode("utf-16-le")
    val_len = val_len_override if val_len_override is not None else len(value)
    buf.extend(struct.pack("<HHH", 0, val_len, val_type))
    buf.extend(key_u16)
    _align4(buf)
    if value:
        buf.extend(value)
        _align4(buf)
    for child in children or []:
        buf.extend(child)
        _align4(buf)
    struct.pack_into("<H", buf, 0, len(buf))
    return bytes(buf)


def build_version_info(version: str) -> bytes:
    major, minor, patch, build = _parse_version_tuple(version)
    ver_ms = (major << 16) | minor
    ver_ls = (patch << 16) | build
    fixed = struct.pack(
        "<13I",
        0xFEEF04BD,  # dwSignature
        0x00010000,  # dwStrucVersion
        ver_ms, ver_ls,  # dwFileVersionMS/LS
        ver_ms, ver_ls,  # dwProductVersionMS/LS
        0x3F,        # dwFileFlagsMask
        0x0,         # dwFileFlags
        0x00040004,  # VOS_NT_WINDOWS32
        0x00000001,  # VFT_APP
        0x0,         # dwFileSubtype
        0x0, 0x0,    # dwFileDateMS/LS
    )
    entries = [
        ("CompanyName", "TokenDanceLab"),
        ("FileDescription", "AgentHub Desktop Workbench"),
        ("FileVersion", version),
        ("InternalName", "agenthub-desktop"),
        ("OriginalFilename", "agenthub-desktop.exe"),
        ("ProductName", "AgentHub"),
        ("ProductVersion", version),
    ]
    str_nodes = []
    for k, v in entries:
        v_u16 = (v + "\x00").encode("utf-16-le")
        str_nodes.append(_ver_node(k, 1, v_u16, val_len_override=len(v) + 1))
    str_table = _ver_node("040904b0", 1, children=str_nodes)
    str_file_info = _ver_node("StringFileInfo", 1, children=[str_table])
    var_node = _ver_node("Translation", 0, struct.pack("<HH", 0x0409, 0x04B0))
    var_file_info = _ver_node("VarFileInfo", 1, children=[var_node])
    return _ver_node("VS_VERSION_INFO", 0, fixed, children=[str_file_info, var_file_info])


def build_manifest_xml(version: str) -> bytes:
    """Build a UTF-8 Windows application manifest (PerMonitorV2 DPI, longPathAware, Common Controls v6)."""
    major, minor, patch, build = _parse_version_tuple(version)
    ver_str = f"{major}.{minor}.{patch}.{build}"
    xml = f"""<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity
    version="{ver_str}"
    processorArchitecture="amd64"
    name="TokenDanceLab.AgentHub"
    type="win32"/>
  <dependency>
    <dependentAssembly>
      <assemblyIdentity
        type="win32"
        name="Microsoft.Windows.Common-Controls"
        version="6.0.0.0"
        processorArchitecture="*"
        publicKeyToken="6595b64144ccf1df"
        language="*"/>
    </dependentAssembly>
  </dependency>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <!-- Windows 10 and Windows 11 -->
      <supportedOS Id="{{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}}"/>
      <!-- Windows 8.1 -->
      <supportedOS Id="{{1f676c76-80e1-4239-95bb-83d0f6d0da78}}"/>
      <!-- Windows 8 -->
      <supportedOS Id="{{4a2f28e3-53b9-4441-ba9c-d69d4a4a6e38}}"/>
      <!-- Windows 7 -->
      <supportedOS Id="{{35138b9a-5d96-4fbd-8e2d-a2440225f93a}}"/>
    </application>
  </compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness>
      <longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>
    </windowsSettings>
  </application>
</assembly>
"""
    return xml.encode("utf-8")


def build_group_icon(entries: list[tuple[int, int, bytes]]) -> bytes:
    """Build RT_GROUP_ICON payload for PNG icon resources."""
    out = bytearray(struct.pack("<HHH", 0, 1, len(entries)))
    for res_id, size, png in entries:
        dim = 0 if size >= 256 else size
        out.extend(struct.pack("<BBBBHHIH", dim, dim, 0, 0, 1, 32, len(png), res_id))
    return bytes(out)


def build_rsrc_coff_amd64(resources: list[tuple[int, int, int, bytes]]) -> bytes:
    """Build a minimal x86_64 COFF object (.syso) containing a .rsrc section."""
    # Group by (type_id -> name_id -> lang_id -> payload)
    tree: dict[int, dict[int, dict[int, bytes]]] = {}
    for type_id, name_id, lang_id, data in resources:
        tree.setdefault(type_id, {}).setdefault(name_id, {})[lang_id] = data

    # Compute directory layout offsets inside .rsrc
    # Level 1: type directory
    # Level 2: name directories
    # Level 3: lang directories
    # Level 4: IMAGE_RESOURCE_DATA_ENTRY (16 bytes each)
    # Level 5: raw payloads (4-byte aligned)
    type_ids = sorted(tree)
    dir_size = 16 + 8 * len(type_ids)
    name_dir_offsets: dict[int, int] = {}
    for tid in type_ids:
        name_dir_offsets[tid] = dir_size
        dir_size += 16 + 8 * len(tree[tid])
    lang_dir_offsets: dict[tuple[int, int], int] = {}
    for tid in type_ids:
        for nid in sorted(tree[tid]):
            lang_dir_offsets[(tid, nid)] = dir_size
            dir_size += 16 + 8 * len(tree[tid][nid])

    data_entries: list[tuple[int, int, int, int, bytes]] = []  # (entry_off, tid, nid, lid, data)
    data_entry_offsets: dict[tuple[int, int, int], int] = {}
    for tid in type_ids:
        for nid in sorted(tree[tid]):
            for lid in sorted(tree[tid][nid]):
                data_entry_offsets[(tid, nid, lid)] = dir_size
                data_entries.append((dir_size, tid, nid, lid, tree[tid][nid][lid]))
                dir_size += 16

    rsrc = bytearray()

    def write_dir(entries: list[tuple[int, int]]) -> None:
        rsrc.extend(struct.pack("<IIHHHH", 0, 0, 0, 0, 0, len(entries)))
        for entry_id, offset in entries:
            rsrc.extend(struct.pack("<II", entry_id, offset))

    write_dir([(tid, 0x80000000 | name_dir_offsets[tid]) for tid in type_ids])
    for tid in type_ids:
        write_dir([(nid, 0x80000000 | lang_dir_offsets[(tid, nid)]) for nid in sorted(tree[tid])])
    for tid in type_ids:
        for nid in sorted(tree[tid]):
            write_dir([(lid, data_entry_offsets[(tid, nid, lid)]) for lid in sorted(tree[tid][nid])])

    assert len(rsrc) == data_entries[0][0]
    payload_offset = dir_size
    relocations = bytearray()
    payloads = bytearray()
    for entry_off, _tid, _nid, _lid, data in data_entries:
        rel_off = payload_offset + len(payloads)
        rsrc.extend(struct.pack("<IIII", rel_off, len(data), 0, 0))
        # IMAGE_REL_AMD64_ADDR32NB (3) referencing symbol 0 (.rsrc section)
        relocations.extend(struct.pack("<IIH", entry_off, 0, 3))
        payloads.extend(data)
        _align4(payloads)
    rsrc.extend(payloads)

    # Assemble COFF header (20) + 1 Section header (40) + rsrc + relocs + 1 symbol (18) + strtab (4)
    sec_raw_off = 20 + 40
    reloc_off = sec_raw_off + len(rsrc)
    symtab_off = reloc_off + len(relocations)
    coff_hdr = struct.pack(
        "<HHIIIHH",
        0x8664,  # IMAGE_FILE_MACHINE_AMD64
        1,       # NumberOfSections
        0,       # TimeDateStamp (deterministic)
        symtab_off,
        1,       # NumberOfSymbols
        0,       # SizeOfOptionalHeader
        0,       # Characteristics
    )
    sec_hdr = struct.pack(
        "<8sIIIIIIHHI",
        b".rsrc\x00\x00\x00",
        0,               # VirtualSize
        0,               # VirtualAddress
        len(rsrc),       # SizeOfRawData
        sec_raw_off,     # PointerToRawData
        reloc_off,       # PointerToRelocations
        0,               # PointerToLinenumbers
        len(data_entries),  # NumberOfRelocations
        0,               # NumberOfLinenumbers
        0x40000040,      # IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ
    )
    symbol = struct.pack("<8sIHHBB", b".rsrc\x00\x00\x00", 0, 1, 0, 3, 0)  # IMAGE_SYM_CLASS_STATIC
    strtab = struct.pack("<I", 4)
    return coff_hdr + sec_hdr + bytes(rsrc) + bytes(relocations) + symbol + strtab


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--version", default="", help="Override workbench version (default: ui/package.json)")
    parser.add_argument("--png", type=Path, default=DEFAULT_PNG, help="Output path for shell/icon.png")
    parser.add_argument("--syso", type=Path, default=DEFAULT_SYSO, help="Output path for Windows .syso")
    args = parser.parse_args()

    version = args.version.strip() or workbench_manifest(ROOT)["version"]
    icon_sizes = [16, 20, 24, 32, 40, 48, 64, 256]
    rendered = [(idx + 1, sz, render_icon_png(sz)) for idx, sz in enumerate(icon_sizes)]

    args.png.write_bytes(rendered[-1][2])  # crisp 256x256 icon.png

    lang_en_us = 0x0409
    resources: list[tuple[int, int, int, bytes]] = []
    for res_id, _sz, png in rendered:
        resources.append((3, res_id, lang_en_us, png))  # RT_ICON = 3
    resources.append((14, 1, lang_en_us, build_group_icon(rendered)))  # RT_GROUP_ICON = 14
    resources.append((16, 1, lang_en_us, build_version_info(version)))  # RT_VERSION = 16
    resources.append((24, 1, lang_en_us, build_manifest_xml(version)))  # RT_MANIFEST = 24

    args.syso.write_bytes(build_rsrc_coff_amd64(resources))
    print(f"Generated {args.png.name} ({len(rendered[-1][2])} B) and {args.syso.name} ({args.syso.stat().st_size} B) for v{version}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
