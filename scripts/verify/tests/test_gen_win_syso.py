#!/usr/bin/env python3
"""Verify Windows COFF (.syso) icon, version, and manifest resource generation."""
from __future__ import annotations

import runpy
import struct
import subprocess
import sys
import tempfile
import unittest
import xml.etree.ElementTree as ET
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
SCRIPT = ROOT / "scripts/release/gen-win-syso.py"
sys.path.insert(0, str(SCRIPT.parent))
GEN = runpy.run_path(str(SCRIPT))

EXPECTED_ICON_SIZES = [16, 20, 24, 32, 40, 48, 64, 256]
RT_ICON = 3
RT_GROUP_ICON = 14
RT_VERSION = 16
RT_MANIFEST = 24
LANG_EN_US = 0x0409


def parse_rsrc_coff_amd64(blob: bytes) -> dict[int, dict[int, dict[int, bytes]]]:
    """Parse a minimal amd64 COFF object's .rsrc section into {type_id: {name_id: {lang_id: data}}}."""
    machine, num_sections, _ts, _sym_off, _num_syms, opt_size, _chars = struct.unpack_from("<HHIIIHH", blob, 0)
    if machine != 0x8664:
        raise AssertionError(f"expected IMAGE_FILE_MACHINE_AMD64 (0x8664), got 0x{machine:x}")
    if num_sections != 1 or opt_size != 0:
        raise AssertionError(f"unexpected COFF layout: sections={num_sections} opt_size={opt_size}")

    sec_name, _vsize, _vaddr, raw_size, raw_ptr, reloc_ptr, _line_ptr, num_relocs, _num_lines, _sec_chars = (
        struct.unpack_from("<8sIIIIIIHHI", blob, 20)
    )
    if sec_name.rstrip(b"\x00") != b".rsrc":
        raise AssertionError(f"expected .rsrc section, got {sec_name!r}")

    rsrc = blob[raw_ptr : raw_ptr + raw_size]

    def read_dir(offset: int) -> list[tuple[int, int]]:
        _c, _ts, _maj, _min, named_cnt, id_cnt = struct.unpack_from("<IIHHHH", rsrc, offset)
        if named_cnt != 0:
            raise AssertionError(f"unexpected named resource entries: {named_cnt}")
        entries: list[tuple[int, int]] = []
        pos = offset + 16
        for _ in range(id_cnt):
            entry_id, child_off = struct.unpack_from("<II", rsrc, pos)
            entries.append((entry_id, child_off))
            pos += 8
        return entries

    out: dict[int, dict[int, dict[int, bytes]]] = {}
    data_entry_offsets: list[int] = []
    for type_id, name_off in read_dir(0):
        if not (name_off & 0x80000000):
            raise AssertionError(f"type {type_id} did not point to a subdirectory")
        for name_id, lang_off in read_dir(name_off & 0x7FFFFFFF):
            if not (lang_off & 0x80000000):
                raise AssertionError(f"resource ({type_id}, {name_id}) did not point to a language directory")
            for lang_id, data_off in read_dir(lang_off & 0x7FFFFFFF):
                if data_off & 0x80000000:
                    raise AssertionError(f"resource ({type_id}, {name_id}, {lang_id}) pointed to a subdirectory")
                data_entry_offsets.append(data_off)
                payload_rva, payload_size, _cp, _res = struct.unpack_from("<IIII", rsrc, data_off)
                out.setdefault(type_id, {}).setdefault(name_id, {})[lang_id] = rsrc[payload_rva : payload_rva + payload_size]

    if num_relocs != len(data_entry_offsets):
        raise AssertionError(f"relocation count {num_relocs} != data entry count {len(data_entry_offsets)}")
    for idx, expected_off in enumerate(data_entry_offsets):
        vaddr, sym_idx, rel_type = struct.unpack_from("<IIH", blob, reloc_ptr + idx * 10)
        if (vaddr, sym_idx, rel_type) != (expected_off, 0, 3):
            raise AssertionError(f"relocation {idx} = {(vaddr, sym_idx, rel_type)}, want {(expected_off, 0, 3)}")

    return out


def png_dimensions(data: bytes) -> tuple[int, int]:
    if not data.startswith(b"\x89PNG\r\n\x1a\n") or data[12:16] != b"IHDR":
        raise AssertionError("payload is not a valid PNG with IHDR")
    return struct.unpack_from(">II", data, 16)


def version_strings(blob: bytes) -> dict[str, str]:
    """Collect the StringFileInfo key/value pairs declared by a VS_VERSIONINFO blob."""
    strings: dict[str, str] = {}

    def align4(offset: int) -> int:
        return (offset + 3) & ~3

    def walk(start: int, end: int) -> None:
        while start + 6 <= end:
            length, value_len, value_type = struct.unpack_from("<HHH", blob, start)
            if length < 6 or start + length > end:
                raise AssertionError(f"malformed version node at offset {start}: length {length}")
            pos = start + 6
            key = []
            while True:
                (code,) = struct.unpack_from("<H", blob, pos)
                pos += 2
                if code == 0:
                    break
                key.append(chr(code))
            value_at = align4(pos)
            value_size = value_len * (2 if value_type == 1 else 1)
            if value_type == 1 and value_len:
                text = blob[value_at : value_at + value_size].decode("utf-16-le")
                strings["".join(key)] = text.removesuffix("\x00")
            walk(align4(value_at + value_size), start + length)
            start += length

    walk(0, len(blob))
    return strings


class GenWinSysoTests(unittest.TestCase):
    def assert_valid_syso(
        self, syso_bytes: bytes, expected_manifest_version: str | None = None, expected_version: str | None = None
    ) -> None:
        rsrc = parse_rsrc_coff_amd64(syso_bytes)

        self.assertEqual(sorted(rsrc.keys()), [RT_ICON, RT_GROUP_ICON, RT_VERSION, RT_MANIFEST])

        # RT_ICON: 8 entries covering 100%..200% Windows DPI sizes.
        icons = rsrc[RT_ICON]
        self.assertEqual(sorted(icons.keys()), list(range(1, len(EXPECTED_ICON_SIZES) + 1)))
        for res_id, expected_size in enumerate(EXPECTED_ICON_SIZES, start=1):
            png = icons[res_id][LANG_EN_US]
            self.assertEqual(png_dimensions(png), (expected_size, expected_size))

        # RT_GROUP_ICON: references all 8 icon entries with matching byte lengths and dimensions.
        group_icon = rsrc[RT_GROUP_ICON][1][LANG_EN_US]
        reserved, icon_type, count = struct.unpack_from("<HHH", group_icon, 0)
        self.assertEqual((reserved, icon_type, count), (0, 1, len(EXPECTED_ICON_SIZES)))
        for idx, expected_size in enumerate(EXPECTED_ICON_SIZES):
            width, height, _colors, _res, planes, bpp, bytes_in_res, res_id = struct.unpack_from(
                "<BBBBHHIH", group_icon, 6 + idx * 14
            )
            expected_dim = 0 if expected_size >= 256 else expected_size
            self.assertEqual((width, height, planes, bpp, res_id), (expected_dim, expected_dim, 1, 32, idx + 1))
            self.assertEqual(bytes_in_res, len(icons[res_id][LANG_EN_US]))

        # RT_VERSION: VS_FIXEDFILEINFO signature present, and the declared version when one is expected.
        version_blob = rsrc[RT_VERSION][1][LANG_EN_US]
        self.assertIn(struct.pack("<I", 0xFEEF04BD), version_blob)
        if expected_version is not None:
            declared = version_strings(version_blob)
            self.assertEqual(
                (declared.get("FileVersion"), declared.get("ProductVersion")),
                (expected_version, expected_version),
            )

        # RT_MANIFEST: valid UTF-8 XML declaring PerMonitorV2, longPathAware, Common Controls v6, supportedOS.
        manifest_bytes = rsrc[RT_MANIFEST][1][LANG_EN_US]
        manifest_text = manifest_bytes.decode("utf-8")
        root = ET.fromstring(manifest_text)
        self.assertEqual(root.tag, "{urn:schemas-microsoft-com:asm.v1}assembly")

        identity = root.find("{urn:schemas-microsoft-com:asm.v1}assemblyIdentity")
        self.assertIsNotNone(identity)
        self.assertEqual(identity.attrib.get("name"), "TokenDanceLab.AgentHub")
        self.assertEqual(identity.attrib.get("processorArchitecture"), "amd64")
        self.assertEqual(identity.attrib.get("type"), "win32")
        if expected_manifest_version is not None:
            self.assertEqual(identity.attrib.get("version"), expected_manifest_version)

        self.assertIn("PerMonitorV2", manifest_text)
        self.assertIn("longPathAware", manifest_text)
        self.assertIn("true/pm", manifest_text)
        self.assertIn("Microsoft.Windows.Common-Controls", manifest_text)
        self.assertIn("{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}", manifest_text)

    def test_build_manifest_xml_normalizes_versions(self) -> None:
        xml_rc = GEN["build_manifest_xml"]("v1.2.3-rc.4").decode("utf-8")
        root = ET.fromstring(xml_rc)
        identity = root.find("{urn:schemas-microsoft-com:asm.v1}assemblyIdentity")
        self.assertIsNotNone(identity)
        self.assertEqual(identity.attrib["version"], "1.2.3.4")

        xml_plain = GEN["build_manifest_xml"]("0.1.0").decode("utf-8")
        root_plain = ET.fromstring(xml_plain)
        identity_plain = root_plain.find("{urn:schemas-microsoft-com:asm.v1}assemblyIdentity")
        self.assertIsNotNone(identity_plain)
        self.assertEqual(identity_plain.attrib["version"], "0.1.0.0")

    def test_cli_generates_png_and_complete_coff_syso(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            png_path = Path(tmp) / "icon.png"
            syso_path = Path(tmp) / "resource_windows_amd64.syso"
            subprocess.run(
                [sys.executable, str(SCRIPT), "--version", "0.2.5-rc.3", "--png", str(png_path), "--syso", str(syso_path)],
                check=True,
                capture_output=True,
                text=True,
            )
            self.assertEqual(png_dimensions(png_path.read_bytes()), (256, 256))
            self.assert_valid_syso(syso_path.read_bytes(), expected_manifest_version="0.2.5.3", expected_version="0.2.5-rc.3")

    def test_rejects_a_resource_left_over_from_an_earlier_release_candidate(self) -> None:
        # 0.1.0-rc.0 and 0.1.0 share the numeric manifest version 0.1.0.0, so only the
        # declared string tells a stale resource apart from a regenerated one.
        with tempfile.TemporaryDirectory() as tmp:
            syso_path = Path(tmp) / "resource_windows_amd64.syso"
            subprocess.run(
                [sys.executable, str(SCRIPT), "--version", "0.1.0-rc.0", "--png", str(Path(tmp) / "icon.png"),
                 "--syso", str(syso_path)],
                check=True,
                capture_output=True,
                text=True,
            )
            with self.assertRaises(AssertionError):
                self.assert_valid_syso(syso_path.read_bytes(), expected_manifest_version="0.1.0.0", expected_version="0.1.0")

    def test_checked_in_syso_matches_the_workbench_version(self) -> None:
        version = GEN["workbench_manifest"](ROOT)["version"]
        major, minor, patch, build = GEN["_parse_version_tuple"](version)
        syso_path = ROOT / "shell" / "resource_windows_amd64.syso"
        self.assert_valid_syso(
            syso_path.read_bytes(),
            expected_manifest_version=f"{major}.{minor}.{patch}.{build}",
            expected_version=version,
        )


if __name__ == "__main__":
    unittest.main()
