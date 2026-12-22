#!/usr/bin/env python3
"""Run Bambu Studio CLI slicing and print a JSON result."""

from __future__ import annotations

import argparse
import html
import hashlib
import json
import os
import platform
import re
import struct
import subprocess
import sys
import tempfile
import zipfile
import zlib
import xml.etree.ElementTree as ET
from pathlib import Path
from typing import Iterable, Optional


MACOS_DEFAULT_BIN = Path("/Applications/BambuStudio.app/Contents/MacOS/BambuStudio")
WINDOWS_DEFAULT_BINS = (
    Path(os.environ.get("ProgramFiles", r"C:\Program Files")) / "Bambu Studio" / "bambu-studio.exe",
    Path(os.environ.get("ProgramFiles", r"C:\Program Files")) / "BambuStudio" / "bambu-studio.exe",
    Path(os.environ.get("LOCALAPPDATA", "")) / "Programs" / "Bambu Studio" / "bambu-studio.exe",
)
OUTPUT_SUFFIXES = (".gcode.3mf", ".3mf", ".gcode", ".gcode.md5", ".png", ".json", ".stl")
GCODE_VECTOR_SETTINGS = {
    "default_filament_colour",
    "default_filament_profile",
    "filament_colour",
    "filament_ids",
    "filament_settings_id",
    "filament_type",
    "filament_vendor",
    "inherits_group",
    "nozzle_diameter",
    "nozzle_type",
    "nozzle_volume",
    "nozzle_volume_type",
    "printer_extruder_id",
    "printer_extruder_variant",
}


def _split_semicolon_values(values: Optional[Iterable[str]]) -> list[str]:
    result: list[str] = []
    for value in values or []:
        for item in str(value).split(";"):
            item = item.strip()
            if item:
                result.append(item)
    return result


def _existing_file(path_text: str, label: str) -> str:
    path = Path(path_text).expanduser()
    if not path.is_file():
        raise argparse.ArgumentTypeError(f"{label} does not exist or is not a file: {path}")
    return str(path)


def _ensure_existing_files(paths: Iterable[str], label: str) -> list[str]:
    checked: list[str] = []
    for path_text in paths:
        checked.append(_existing_file(path_text, label))
    return checked


def _resolve_bambu_studio_bin(explicit: Optional[str]) -> str:
    candidates: list[Path] = []
    if explicit:
        candidates.append(Path(explicit).expanduser())
    env_path = os.environ.get("BAMBU_STUDIO_BIN")
    if env_path:
        candidates.append(Path(env_path).expanduser())
    if platform.system() == "Darwin":
        candidates.append(MACOS_DEFAULT_BIN)
    if platform.system() == "Windows":
        candidates.extend(WINDOWS_DEFAULT_BINS)

    for candidate in candidates:
        if candidate.is_file():
            return str(candidate)

    searched = [str(path) for path in candidates] or ["BAMBU_STUDIO_BIN"]
    raise FileNotFoundError(
        "Bambu Studio CLI binary was not found. "
        "Pass --bambu-studio-bin or set BAMBU_STUDIO_BIN. Searched: "
        + ", ".join(searched)
    )


def _collect_outputs(output_dir: Path) -> list[dict[str, object]]:
    if not output_dir.exists():
        return []
    files: list[dict[str, object]] = []
    for path in output_dir.rglob("*"):
        if not path.is_file():
            continue
        if not path.name.lower().endswith(OUTPUT_SUFFIXES):
            continue
        stat = path.stat()
        files.append(
            {
                "path": str(path),
                "name": path.name,
                "size": stat.st_size,
                "mtime": int(stat.st_mtime),
            }
        )
    files.sort(key=lambda item: str(item["path"]))
    return files


def _find_gcode_file(output_dir: Path, plate: Optional[str]) -> Optional[Path]:
    candidates: list[Path] = []
    if plate and plate != "0":
        candidates.extend(output_dir.rglob(f"plate_{plate}.gcode"))
        candidates.extend(output_dir.rglob(f"*plate*{plate}*.gcode"))
    candidates.extend(output_dir.rglob("*.gcode"))
    seen: set[Path] = set()
    for candidate in candidates:
        if candidate in seen or not candidate.is_file():
            continue
        seen.add(candidate)
        return candidate
    return None


def _guess_template_3mf(args: argparse.Namespace) -> Optional[Path]:
    if args.template_3mf:
        return Path(args.template_3mf).expanduser()
    return None


def _template_quality(template_path: Path, plate: str) -> dict[str, object]:
    with zipfile.ZipFile(template_path, "r") as archive:
        names = set(archive.namelist())
        return {
            "has_plate_json": f"Metadata/plate_{plate}.json" in names,
            "has_slice_info": "Metadata/slice_info.config" in names,
            "has_project_settings": "Metadata/project_settings.config" in names,
            "has_model_settings": "Metadata/model_settings.config" in names,
            "has_plate_png": f"Metadata/plate_{plate}.png" in names,
            "has_gcode": f"Metadata/plate_{plate}.gcode" in names,
        }


def _require_template_quality(template_path: Path, plate: str, allow_incomplete: bool) -> dict[str, object]:
    quality = _template_quality(template_path, plate)
    missing = [key for key in ("has_plate_json", "has_slice_info", "has_project_settings", "has_model_settings") if not quality[key]]
    if missing and not allow_incomplete:
        raise ValueError(
            "Template 3MF is incomplete for printer-ready .gcode.3mf packaging. "
            "Use a Bambu Studio GUI-exported .gcode.3mf as --template-3mf, or pass "
            "--allow-incomplete-template if you only need a best-effort package. Missing: "
            + ", ".join(missing)
        )
    return quality


def _parse_gcode_header(gcode_data: bytes) -> dict[str, str]:
    values: dict[str, str] = {}
    for raw_line in gcode_data.decode("utf-8", errors="replace").splitlines():
        if not raw_line.startswith(";"):
            continue
        line = raw_line[1:].strip()
        if " = " not in line:
            continue
        key, value = line.split(" = ", 1)
        key = key.strip()
        value = value.strip()
        if key and key not in values:
            values[key] = value
    return values


def _duration_seconds(value: str) -> int:
    units = {"d": 86400.0, "h": 3600.0, "m": 60.0, "s": 1.0}
    matches = re.findall(r"([0-9]+(?:\.[0-9]+)?)\s*([dhms])", str(value).lower())
    if matches:
        return int(round(sum(float(amount) * units[unit] for amount, unit in matches)))
    try:
        return int(round(float(str(value).strip())))
    except ValueError:
        return 0


def _comment_numbers(value: str) -> list[float]:
    return [float(item) for item in re.findall(r"-?[0-9]+(?:\.[0-9]+)?", str(value))]


def _gcode_statistics(gcode_data: bytes, result_path: Path) -> dict[str, object]:
    stats: dict[str, object] = {
        "client_version": "",
        "prediction": 0,
        "model_printing_time": 0,
        "total_layers": 0,
        "filament_lengths_mm": [],
        "filament_weights_g": [],
        "filaments": [],
    }
    for raw_line in gcode_data.decode("utf-8", errors="replace").splitlines()[:64]:
        line = raw_line.strip()
        version_match = re.match(r"^;\s*BambuStudio\s+(.+?)\s*$", line, re.IGNORECASE)
        if version_match:
            stats["client_version"] = version_match.group(1).strip()
            continue
        time_match = re.match(
            r"^;\s*model printing time:\s*(.*?);\s*total estimated time:\s*(.*?)\s*$",
            line,
            re.IGNORECASE,
        )
        if time_match:
            stats["model_printing_time"] = _duration_seconds(time_match.group(1))
            stats["prediction"] = _duration_seconds(time_match.group(2))
            continue
        layer_match = re.match(r"^;\s*total layer number\s*:\s*([0-9]+)", line, re.IGNORECASE)
        if layer_match:
            stats["total_layers"] = int(layer_match.group(1))
            continue
        length_match = re.match(r"^;\s*total filament length\s*\[mm\]\s*:\s*(.+)$", line, re.IGNORECASE)
        if length_match:
            stats["filament_lengths_mm"] = _comment_numbers(length_match.group(1))
            continue
        weight_match = re.match(r"^;\s*total filament weight\s*\[g\]\s*:\s*(.+)$", line, re.IGNORECASE)
        if weight_match:
            stats["filament_weights_g"] = _comment_numbers(weight_match.group(1))

    result: dict[str, object] = {}
    if result_path.is_file():
        try:
            loaded = json.loads(result_path.read_text(encoding="utf-8"))
            if isinstance(loaded, dict):
                result = loaded
        except (OSError, ValueError):
            pass
    plates = result.get("sliced_plates")
    plate_result = plates[0] if isinstance(plates, list) and plates and isinstance(plates[0], dict) else {}
    if not stats["prediction"]:
        stats["prediction"] = int(round(float(plate_result.get("total_predication") or 0)))
    result_filaments = plate_result.get("filaments")
    if isinstance(result_filaments, list):
        stats["filaments"] = [item for item in result_filaments if isinstance(item, dict)]
        result_weights = [float(item.get("total_used_g") or item.get("main_used_g") or 0) for item in stats["filaments"]]
        header_weights = stats["filament_weights_g"]
        if not isinstance(header_weights, list) or len(header_weights) != len(result_weights):
            stats["filament_weights_g"] = result_weights
    return stats


def _json_scalar(raw: Optional[str]) -> Optional[object]:
    if raw is None:
        return None
    value = raw.strip()
    if value.startswith('"') and value.endswith('"'):
        return value[1:-1]
    if value.lower() == "true":
        return True
    if value.lower() == "false":
        return False
    try:
        if "." in value:
            return float(value)
        return int(value)
    except ValueError:
        return value


def _json_list(raw: Optional[str]) -> Optional[list[object]]:
    scalar = _json_scalar(raw)
    if scalar is None:
        return None
    return [scalar]


def _gcode_config_parts(raw: str) -> list[str]:
    parts: list[str] = []
    current: list[str] = []
    quoted = False
    escaped = False
    for character in str(raw):
        if escaped:
            current.append(character)
            escaped = False
            continue
        if character == "\\" and quoted:
            current.append(character)
            escaped = True
            continue
        if character == '"':
            quoted = not quoted
            current.append(character)
            continue
        if character == ";" and not quoted:
            parts.append("".join(current))
            current = []
            continue
        current.append(character)
    parts.append("".join(current))
    return parts


def _gcode_config_string(raw: str) -> str:
    value = str(raw).strip()
    if len(value) >= 2 and value.startswith('"') and value.endswith('"'):
        try:
            decoded = json.loads(value)
            if isinstance(decoded, str):
                return decoded
        except (TypeError, ValueError):
            return value[1:-1].replace('\\"', '"').replace("\\\\", "\\")
    return value


def _gcode_config_value(raw: str, type_hint: object = None) -> object:
    parts = _gcode_config_parts(raw)
    values = [_gcode_config_string(part) for part in parts]
    if isinstance(type_hint, list) or len(values) > 1:
        return values
    return values[0] if values else ""


def _project_settings_type_hints(data: bytes, preset_paths: Iterable[str]) -> dict[str, object]:
    hints: dict[str, object] = {}
    try:
        template = json.loads(data.decode("utf-8", errors="replace"))
        if isinstance(template, dict):
            hints.update(template)
    except Exception:
        pass
    for path_text in preset_paths:
        try:
            payload = json.loads(Path(path_text).read_text(encoding="utf-8"))
        except Exception:
            continue
        if isinstance(payload, dict):
            hints.update(payload)
    return hints


def _patch_project_settings(
    data: bytes,
    header: dict[str, str],
    layer_height: Optional[str],
    overrides: Optional[dict[str, object]] = None,
    type_hints: Optional[dict[str, object]] = None,
    preset_names: Optional[dict[str, object]] = None,
) -> bytes:
    text = data.decode("utf-8", errors="replace")
    try:
        payload = json.loads(text)
    except Exception:
        return data

    hints = dict(payload)
    hints.update(type_hints or {})
    for key, raw_value in header.items():
        type_hint = hints.get(key)
        if type_hint is None and key in GCODE_VECTOR_SETTINGS:
            type_hint = []
        payload[key] = _gcode_config_value(raw_value, type_hint)
    if layer_height:
        payload["layer_height"] = str(layer_height)
        payload["initial_layer_print_height"] = str(layer_height)
    if overrides:
        payload.update(overrides)
    if preset_names:
        printer = str(preset_names.get("printer") or "").strip()
        process = str(preset_names.get("process") or "").strip()
        filaments = [str(value).strip() for value in preset_names.get("filaments", []) if str(value).strip()]
        if printer:
            payload["printer_settings_id"] = printer
        if process:
            payload["print_settings_id"] = process
            payload["default_print_profile"] = process
        if filaments:
            payload["filament_settings_id"] = filaments
    payload["name"] = "project_settings"
    return json.dumps(payload, ensure_ascii=False, indent=4).encode("utf-8")


def _bed_type_from_project_settings(project_settings: bytes) -> str:
    try:
        payload = json.loads(project_settings.decode("utf-8", errors="replace"))
    except Exception:
        return "textured_plate"
    raw = str(payload.get("curr_bed_type") or "").lower()
    if "cool" in raw:
        return "cool_plate"
    if "engineering" in raw:
        return "eng_plate"
    if "high" in raw or "smooth" in raw:
        return "hot_plate"
    if "supertack" in raw:
        return "supertack_plate"
    return "textured_plate"


def _filament_colors_from_project_settings(project_settings: bytes) -> list[str]:
    try:
        payload = json.loads(project_settings.decode("utf-8", errors="replace"))
    except Exception:
        return ["#FFFFFF"]
    colors = payload.get("filament_colour") or payload.get("default_filament_colour")
    if isinstance(colors, list) and colors:
        return [str(color) for color in colors]
    return ["#FFFFFF"]


def _float_from_header(header: dict[str, str], key: str, default: float) -> float:
    value = _json_scalar(header.get(key))
    try:
        return float(value)
    except (TypeError, ValueError):
        return default


def _build_plate_json(result_path: Path, project_settings: bytes, header: dict[str, str], plate: str, layer_height: Optional[str]) -> bytes:
    result: dict[str, object] = {}
    if result_path.is_file():
        try:
            result = json.loads(result_path.read_text(encoding="utf-8"))
        except Exception:
            result = {}
    plates = result.get("sliced_plates") if isinstance(result, dict) else None
    plate_result = plates[0] if isinstance(plates, list) and plates and isinstance(plates[0], dict) else {}
    objects = plate_result.get("objects") if isinstance(plate_result, dict) else None
    bbox_objects: list[dict[str, object]] = []
    min_x = min_y = None
    max_x = max_y = None
    if isinstance(objects, list):
        for item in objects:
            if not isinstance(item, dict):
                continue
            bbox = item.get("bbox")
            if not isinstance(bbox, dict):
                continue
            x = float(bbox.get("x", 0) or 0)
            y = float(bbox.get("y", 0) or 0)
            width = float(bbox.get("width", 0) or 0)
            depth = float(bbox.get("depth", 0) or 0)
            obj_bbox = [x, y, x + width, y + depth]
            bbox_objects.append({
                "area": width * depth,
                "bbox": obj_bbox,
                "id": item.get("id", len(bbox_objects) + 1),
                "layer_height": float(layer_height or result.get("layer_height") or 0.2),
                "name": str(item.get("name") or f"object_{len(bbox_objects) + 1}"),
            })
            min_x = obj_bbox[0] if min_x is None else min(min_x, obj_bbox[0])
            min_y = obj_bbox[1] if min_y is None else min(min_y, obj_bbox[1])
            max_x = obj_bbox[2] if max_x is None else max(max_x, obj_bbox[2])
            max_y = obj_bbox[3] if max_y is None else max(max_y, obj_bbox[3])
    bbox_all = [min_x or 0, min_y or 0, max_x or 0, max_y or 0]
    plate_payload = {
        "bbox_all": bbox_all,
        "bbox_objects": bbox_objects,
        "bed_type": _bed_type_from_project_settings(project_settings),
        "filament_colors": _filament_colors_from_project_settings(project_settings),
        "filament_ids": [0],
        "first_extruder": 0,
        "first_layer_time": float(plate_result.get("first_layer_time") or 0),
        "is_seq_print": False,
        "nozzle_diameter": _float_from_header(header, "nozzle_diameter", 0.4),
        "version": 2,
    }
    return json.dumps(plate_payload, ensure_ascii=False, separators=(",", ":")).encode("utf-8")


def _select_packaging_template(args: argparse.Namespace, plate: str) -> Optional[Path]:
    guessed = _guess_template_3mf(args)
    if guessed is not None:
        return guessed
    for input_path in args.original_inputs:
        candidate = Path(input_path).expanduser()
        name_lower = candidate.name.lower()
        if candidate.suffix.lower() == ".3mf" or name_lower.endswith(".gcode.3mf"):
            return candidate
    return None


def _is_non_target_plate_metadata(filename: str, plate: str) -> bool:
    match = re.match(r"^Metadata/plate_(\d+)\.(?:json|png|jpg|jpeg|gcode|gcode\.md5)$", filename, re.IGNORECASE)
    return bool(match and match.group(1) != str(plate))


def _is_plate_preview_metadata(filename: str) -> bool:
    return bool(
        re.match(
            r"^Metadata/(?:plate|plate_no_light|top|pick)_\d+(?:_small)?\.(?:png|jpg|jpeg)$",
            filename,
            re.IGNORECASE,
        )
    )

def _xml_bytes(value: str) -> bytes:
    return value.strip().encode("utf-8")


def _content_types_xml() -> bytes:
    return _xml_bytes("""
<?xml version="1.0" encoding="UTF-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
 <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
 <Default Extension="model" ContentType="application/vnd.ms-package.3dmanufacturing-3dmodel+xml"/>
 <Default Extension="png" ContentType="image/png"/>
 <Default Extension="gcode" ContentType="text/x.gcode"/>
</Types>
""")


def _root_relationships_xml(plate: str) -> bytes:
    return _xml_bytes(f"""
<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
 <Relationship Target="/3D/3dmodel.model" Id="rel-1" Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel"/>
 <Relationship Target="/Metadata/plate_{plate}.png" Id="rel-2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/thumbnail"/>
 <Relationship Target="/Metadata/plate_{plate}.png" Id="rel-3" Type="http://schemas.bambulab.com/package/2021/cover-thumbnail-middle"/>
</Relationships>
""")


def _empty_3mf_model_xml() -> bytes:
    return _xml_bytes("""
<?xml version="1.0" encoding="UTF-8"?>
<model unit="millimeter" xml:lang="zh-CN" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02" xmlns:BambuStudio="http://schemas.bambulab.com/package/2021">
 <metadata name="Application">BambuStudio</metadata>
 <metadata name="BambuStudio:3mfVersion">1</metadata>
 <resources/>
 <build/>
</model>
""")


def _gcode_3mf_model_xml(source_data: Optional[bytes], plate: str) -> bytes:
    if not source_data:
        return _empty_3mf_model_xml()
    try:
        root = ET.fromstring(source_data)
    except ET.ParseError:
        return _empty_3mf_model_xml()
    root.attrib.pop("requiredextensions", None)
    child_names: set[str] = set()
    for child in list(root):
        local_name = child.tag.rsplit("}", 1)[-1]
        child_names.add(local_name)
        if local_name in {"resources", "build"}:
            child.clear()
        elif local_name == "metadata":
            name = str(child.attrib.get("name") or "")
            if name in {"Thumbnail_Middle", "Thumbnail_Small"}:
                child.text = f"/Metadata/plate_{plate}.png"
    namespace = root.tag[1:].split("}", 1)[0] if root.tag.startswith("{") else ""
    qualified = (lambda name: f"{{{namespace}}}{name}") if namespace else (lambda name: name)
    for required in ("resources", "build"):
        if required not in child_names:
            ET.SubElement(root, qualified(required))
    if namespace:
        ET.register_namespace("", namespace)
    ET.register_namespace("BambuStudio", "http://schemas.bambulab.com/package/2021")
    return b'<?xml version="1.0" encoding="UTF-8"?>\n' + ET.tostring(root, encoding="utf-8")


def _model_settings_values(source_data: Optional[bytes]) -> dict[str, str]:
    if not source_data:
        return {}
    try:
        root = ET.fromstring(source_data)
    except ET.ParseError:
        return {}
    values: dict[str, str] = {}
    for element in root.iter():
        if element.tag.rsplit("}", 1)[-1] != "plate":
            continue
        for child in element:
            if child.tag.rsplit("}", 1)[-1] != "metadata":
                continue
            key = str(child.attrib.get("key") or "")
            if key:
                values[key] = str(child.attrib.get("value") or "")
        break
    return values


def _model_settings_xml(plate: str, source_data: Optional[bytes] = None, available_files: Optional[set[str]] = None) -> bytes:
    source = _model_settings_values(source_data)
    available = available_files or set()
    optional_metadata = []
    for key, filename in (
        ("thumbnail_no_light_file", f"Metadata/plate_no_light_{plate}.png"),
        ("top_file", f"Metadata/top_{plate}.png"),
        ("pick_file", f"Metadata/pick_{plate}.png"),
    ):
        if filename in available:
            optional_metadata.append(f'  <metadata key="{key}" value="{filename}"/>')
    map_metadata = []
    for key in ("filament_map_mode", "filament_maps", "filament_volume_maps"):
        if key in source:
            map_metadata.append(
                f'  <metadata key="{key}" value="{html.escape(source[key], quote=True)}"/>'
            )
    extra = "\n".join(map_metadata + optional_metadata)
    if extra:
        extra += "\n"
    plater_name = source.get("plater_name") or f"盘 {plate}"
    return _xml_bytes(f"""
<?xml version="1.0" encoding="UTF-8"?>
<config>
 <plate>
  <metadata key="plater_id" value="{html.escape(plate, quote=True)}"/>
  <metadata key="plater_name" value="{html.escape(plater_name, quote=True)}"/>
  <metadata key="locked" value="false"/>
{extra}  <metadata key="gcode_file" value="Metadata/plate_{html.escape(plate, quote=True)}.gcode"/>
  <metadata key="thumbnail_file" value="Metadata/plate_{html.escape(plate, quote=True)}.png"/>
  <metadata key="pattern_bbox_file" value="Metadata/plate_{html.escape(plate, quote=True)}.json"/>
 </plate>
</config>
""")


def _printer_model_id(project_settings: dict[str, object]) -> str:
    explicit = str(project_settings.get("model_id") or project_settings.get("printer_model_id") or "").strip()
    if explicit:
        return explicit
    model_name = str(project_settings.get("printer_model") or "").strip()
    if model_name:
        machine_root = _bambu_config_root() / "system"
        for candidate in machine_root.glob(f"*/machine/{model_name}.json"):
            try:
                payload = json.loads(candidate.read_text(encoding="utf-8"))
            except Exception:
                continue
            model_id = str(payload.get("model_id") or "").strip()
            if model_id:
                return model_id
    return model_name or str(project_settings.get("printer_settings_id") or "")


def _setting_values(project_settings: dict[str, object], key: str, default: str = "") -> list[str]:
    value = project_settings.get(key)
    if isinstance(value, list):
        return [str(item) for item in value]
    if value not in (None, ""):
        return [str(value)]
    return [default]


def _setting_enabled(project_settings: dict[str, object], key: str) -> bool:
    value = project_settings.get(key)
    if isinstance(value, list):
        value = value[0] if value else False
    return str(value).strip().lower() in {"1", "true", "yes", "on"}


def _slice_info_xml(
    plate: str,
    plate_json_data: bytes,
    project_settings_data: bytes,
    stats: Optional[dict[str, object]] = None,
) -> bytes:
    try:
        plate_payload = json.loads(plate_json_data.decode("utf-8"))
    except (ValueError, UnicodeDecodeError):
        plate_payload = {}
    try:
        project_settings = json.loads(project_settings_data.decode("utf-8"))
    except (ValueError, UnicodeDecodeError):
        project_settings = {}
    stats = stats or {}
    nozzle = float(plate_payload.get("nozzle_diameter") or 0.4)
    printer = _printer_model_id(project_settings)
    filament_types = _setting_values(project_settings, "filament_type")
    filament_colors = [str(item) for item in (plate_payload.get("filament_colors") or ["#FFFFFF"])]
    filament_ids = _setting_values(project_settings, "filament_ids")
    filament_densities = _setting_values(project_settings, "filament_density", "1.24")
    filament_diameters = _setting_values(project_settings, "filament_diameter", "1.75")
    weights = stats.get("filament_weights_g") if isinstance(stats.get("filament_weights_g"), list) else []
    lengths = stats.get("filament_lengths_mm") if isinstance(stats.get("filament_lengths_mm"), list) else []
    result_filaments = stats.get("filaments") if isinstance(stats.get("filaments"), list) else []
    filament_count = max(1, len(filament_types), len(filament_colors), len(filament_ids), len(weights), len(result_filaments))

    root = ET.Element("config")
    header_element = ET.SubElement(root, "header")
    ET.SubElement(header_element, "header_item", {"key": "X-BBL-Client-Type", "value": "slicer"})
    client_version = str(stats.get("client_version") or "").strip()
    if client_version:
        ET.SubElement(header_element, "header_item", {"key": "X-BBL-Client-Version", "value": client_version})
    plate_element = ET.SubElement(root, "plate")

    def metadata(key: str, value: object) -> None:
        ET.SubElement(plate_element, "metadata", {"key": key, "value": str(value)})

    prediction = int(stats.get("prediction") or 0)
    total_weight = sum(float(item) for item in weights)
    metadata("index", plate)
    metadata("extruder_type", "0")
    metadata("nozzle_volume_type", "0")
    metadata("printer_model_id", printer)
    metadata("nozzle_diameters", f"{nozzle:g}")
    metadata("timelapse_type", "0")
    metadata("prediction", prediction)
    metadata("weight", f"{total_weight:.2f}")
    metadata("first_layer_time", f"{float(plate_payload.get('first_layer_time') or 0):.6f}")
    metadata("outside", "false")
    metadata("support_used", str(_setting_enabled(project_settings, "enable_support")).lower())
    metadata("label_object_enabled", "false")
    metadata("enable_filament_dynamic_map", str(_setting_enabled(project_settings, "enable_filament_dynamic_map")).lower())
    metadata("has_filament_switcher", str(_setting_enabled(project_settings, "has_filament_switcher")).lower())
    metadata("filament_maps", "1")
    metadata("limit_filament_maps", "0")

    for item in plate_payload.get("bbox_objects") or []:
        if isinstance(item, dict):
            ET.SubElement(
                plate_element,
                "object",
                {
                    "identify_id": str(item.get("id") or ""),
                    "name": str(item.get("name") or ""),
                    "skipped": "false",
                },
            )

    for index in range(filament_count):
        weight = float(weights[index]) if index < len(weights) else 0.0
        if len(lengths) == filament_count:
            used_m = float(lengths[index]) / 1000.0
        else:
            try:
                density = float(filament_densities[min(index, len(filament_densities) - 1)])
                diameter = float(filament_diameters[min(index, len(filament_diameters) - 1)])
                used_m = weight / density / (3.141592653589793 * (diameter / 2.0) ** 2) if density > 0 and diameter > 0 else 0.0
            except (TypeError, ValueError):
                used_m = 0.0
        ET.SubElement(
            plate_element,
            "filament",
            {
                "id": str(index + 1),
                "tray_info_idx": filament_ids[min(index, len(filament_ids) - 1)],
                "type": filament_types[min(index, len(filament_types) - 1)],
                "color": filament_colors[min(index, len(filament_colors) - 1)],
                "used_m": f"{used_m:.2f}",
                "used_g": f"{weight:.2f}",
                "group_id": "0",
                "nozzle_diameter": f"{nozzle:.2f}",
                "volume_type": "Standard",
                "used_for_object": "true",
                "used_for_support": "false",
            },
        )
    ET.SubElement(
        plate_element,
        "nozzle",
        {"id": "0", "extruder_id": "1", "nozzle_diameter": f"{nozzle:g}", "volume_type": "Standard"},
    )
    total_layers = int(stats.get("total_layers") or 0)
    if total_layers > 0:
        lists_element = ET.SubElement(plate_element, "layer_filament_lists")
        ET.SubElement(
            lists_element,
            "layer_filament_list",
            {"filament_list": "0", "layer_ranges": f"0 {total_layers - 1}"},
        )
    return ET.tostring(root, encoding="utf-8", xml_declaration=True)


def _model_settings_relationships_xml(plate: str) -> bytes:
    return _xml_bytes(f"""
<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
 <Relationship Target="/Metadata/plate_{html.escape(plate, quote=True)}.gcode" Id="rel-1" Type="http://schemas.bambulab.com/package/2021/gcode"/>
</Relationships>
""")


def _png_chunk(kind: bytes, data: bytes) -> bytes:
    return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xFFFFFFFF)


def _plate_thumbnail_png(plate_json_data: bytes, project_settings_data: bytes, size: int = 512) -> bytes:
    try:
        payload = json.loads(plate_json_data.decode("utf-8"))
    except (ValueError, UnicodeDecodeError):
        payload = {}
    try:
        project = json.loads(project_settings_data.decode("utf-8"))
    except (ValueError, UnicodeDecodeError):
        project = {}
    canvas = bytearray((247, 248, 250) * (size * size))

    def fill_rect(x0: int, y0: int, x1: int, y1: int, color: tuple[int, int, int]) -> None:
        x0, x1 = sorted((max(0, x0), min(size - 1, x1)))
        y0, y1 = sorted((max(0, y0), min(size - 1, y1)))
        row = bytes(color) * max(0, x1 - x0 + 1)
        for y in range(y0, y1 + 1):
            start = (y * size + x0) * 3
            canvas[start:start + len(row)] = row

    margin = 34
    fill_rect(margin, margin, size - margin, size - margin, (224, 229, 232))
    for line in range(margin, size - margin + 1, 44):
        fill_rect(line, margin, line, size - margin, (201, 209, 213))
        fill_rect(margin, line, size - margin, line, (201, 209, 213))
    fill_rect(margin, margin, size - margin, margin + 2, (91, 108, 114))
    fill_rect(margin, size - margin - 2, size - margin, size - margin, (91, 108, 114))
    fill_rect(margin, margin, margin + 2, size - margin, (91, 108, 114))
    fill_rect(size - margin - 2, margin, size - margin, size - margin, (91, 108, 114))

    bed_width = bed_depth = 256.0
    printable_area = project.get("printable_area")
    if isinstance(printable_area, list):
        points = []
        for item in printable_area:
            try:
                x, y = (float(value) for value in str(item).lower().split("x", 1))
                points.append((x, y))
            except (TypeError, ValueError):
                continue
        if points:
            bed_width = max(x for x, _ in points) or bed_width
            bed_depth = max(y for _, y in points) or bed_depth
    colors = payload.get("filament_colors") or ["#00AE42"]
    objects = payload.get("bbox_objects") if isinstance(payload.get("bbox_objects"), list) else []
    drawable = size - margin * 2
    for index, item in enumerate(objects):
        bbox = item.get("bbox") if isinstance(item, dict) else None
        if not isinstance(bbox, list) or len(bbox) < 4:
            continue
        try:
            x0, y0, x1, y1 = (float(value) for value in bbox[:4])
        except (TypeError, ValueError):
            continue
        raw_color = str(colors[index % len(colors)] if isinstance(colors, list) and colors else "#00AE42").lstrip("#")[:6]
        try:
            color = tuple(int(raw_color[offset:offset + 2], 16) for offset in (0, 2, 4))
        except ValueError:
            color = (0, 174, 66)
        px0 = margin + round(x0 / bed_width * drawable)
        px1 = margin + round(x1 / bed_width * drawable)
        py0 = size - margin - round(y1 / bed_depth * drawable)
        py1 = size - margin - round(y0 / bed_depth * drawable)
        fill_rect(px0, py0, px1, py1, color)  # type: ignore[arg-type]
        fill_rect(px0, py0, px1, min(py0 + 3, py1), (255, 255, 255))

    scanlines = b"".join(b"\x00" + bytes(canvas[row * size * 3:(row + 1) * size * 3]) for row in range(size))
    header = struct.pack(">IIBBBBB", size, size, 8, 2, 0, 0, 0)
    return b"\x89PNG\r\n\x1a\n" + _png_chunk(b"IHDR", header) + _png_chunk(b"IDAT", zlib.compress(scanlines, 9)) + _png_chunk(b"IEND", b"")


def _validate_gcode_3mf(package_path: Path, plate: str) -> dict[str, object]:
    gcode_name = f"Metadata/plate_{plate}.gcode"
    md5_name = f"{gcode_name}.md5"
    with zipfile.ZipFile(package_path, "r") as archive:
        names = set(archive.namelist())
        has_gcode = gcode_name in names
        has_md5 = md5_name in names
        md5_ok = False
        if has_gcode and has_md5:
            actual = hashlib.md5(archive.read(gcode_name)).hexdigest()
            expected = archive.read(md5_name).decode("utf-8", errors="replace").strip()
            md5_ok = actual == expected
        checks = {
            "path": str(package_path),
            "plate": plate,
            "has_gcode": has_gcode,
            "has_gcode_md5": has_md5,
            "gcode_md5_ok": md5_ok,
            "has_plate_json": f"Metadata/plate_{plate}.json" in names,
            "has_slice_info": "Metadata/slice_info.config" in names,
            "has_project_settings": "Metadata/project_settings.config" in names,
            "has_model_settings": "Metadata/model_settings.config" in names,
            "has_content_types": "[Content_Types].xml" in names,
            "has_root_relationships": "_rels/.rels" in names,
            "has_3d_model": "3D/3dmodel.model" in names,
            "has_plate_thumbnail": f"Metadata/plate_{plate}.png" in names,
            "has_model_settings_relationships": "Metadata/_rels/model_settings.config.rels" in names,
            "entry_count": len(names),
        }
        required = (
            "has_gcode", "has_gcode_md5", "gcode_md5_ok", "has_plate_json", "has_slice_info",
            "has_project_settings", "has_model_settings", "has_content_types", "has_root_relationships",
            "has_3d_model", "has_plate_thumbnail", "has_model_settings_relationships",
        )
        checks["structure_ok"] = all(bool(checks[key]) for key in required)
        checks["printable"] = checks["structure_ok"]
        return checks


def _package_gcode_3mf(args: argparse.Namespace) -> Optional[dict[str, object]]:
    if not args.package_gcode_3mf:
        return None
    if args.slice in (None, "", "0"):
        raise ValueError("--package-gcode-3mf requires slicing one plate, for example --slice 1")

    plate = str(args.package_plate or args.slice)
    template_path = _select_packaging_template(args, plate)
    template_quality: dict[str, object] = {"synthetic": True}

    gcode_path = _find_gcode_file(args.output_dir, str(args.slice))
    if gcode_path is None:
        raise FileNotFoundError(f"No sliced .gcode file was found in {args.output_dir}")

    output_path = Path(args.package_gcode_3mf).expanduser()
    if not output_path.is_absolute():
        output_path = args.output_dir / output_path
    output_path.parent.mkdir(parents=True, exist_ok=True)

    gcode_name = f"Metadata/plate_{plate}.gcode"
    md5_name = f"{gcode_name}.md5"
    gcode_data = gcode_path.read_bytes()
    gcode_md5 = hashlib.md5(gcode_data).hexdigest()
    header = _parse_gcode_header(gcode_data)
    result_path = args.output_dir / "result.json"
    stats = _gcode_statistics(gcode_data, result_path)
    preset_paths = _split_semicolon_values(getattr(args, "load_settings", None))
    preset_paths.extend(_split_semicolon_values(getattr(args, "load_filaments", None)))
    preset_names = {
        "printer": getattr(args, "machine_preset", ""),
        "process": getattr(args, "process_preset", ""),
        "filaments": list(getattr(args, "filament_preset", None) or []),
    }
    rendered_thumbnail_data: Optional[bytes] = None
    rendered_thumbnail_path = Path(str(getattr(args, "rendered_thumbnail_path", "") or ""))
    if rendered_thumbnail_path.is_file():
        candidate = rendered_thumbnail_path.read_bytes()
        if candidate.startswith(b"\x89PNG\r\n\x1a\n"):
            rendered_thumbnail_data = candidate

    with zipfile.ZipFile(output_path, "w", zipfile.ZIP_DEFLATED) as output:
        written: set[str] = set()
        project_settings_data: Optional[bytes] = None
        template_model_data: Optional[bytes] = None
        template_model_settings_data: Optional[bytes] = None
        if template_path is not None:
            if not template_path.is_file():
                raise FileNotFoundError(f"Template 3MF does not exist: {template_path}")
            template_quality = _template_quality(template_path, plate)
            with zipfile.ZipFile(template_path, "r") as template:
                for item in template.infolist():
                    if item.is_dir():
                        continue
                    if _is_non_target_plate_metadata(item.filename, plate) or _is_plate_preview_metadata(item.filename):
                        continue
                    if item.filename.endswith(".gcode") or item.filename.endswith(".gcode.md5"):
                        continue
                    data = template.read(item.filename)
                    if item.filename == "Metadata/project_settings.config":
                        type_hints = _project_settings_type_hints(data, preset_paths)
                        data = _patch_project_settings(
                            data,
                            header,
                            args.layer_height,
                            _slice_setting_overrides(getattr(args, "slice_settings", None)),
                            type_hints,
                            preset_names,
                        )
                        project_settings_data = data
                    elif item.filename == "Metadata/model_settings.config":
                        template_model_settings_data = data
                        continue
                    elif item.filename == "3D/3dmodel.model":
                        template_model_data = data
                        continue
                    elif item.filename in {
                        "Metadata/slice_info.config",
                        "Metadata/_rels/model_settings.config.rels",
                        "_rels/.rels",
                        f"Metadata/plate_{plate}.json",
                    }:
                        continue
                    output.writestr(item, data)
                    written.add(item.filename)
        if project_settings_data is None:
            project_settings_data = _patch_project_settings(
                b"{}",
                header,
                args.layer_height,
                _slice_setting_overrides(getattr(args, "slice_settings", None)),
                _project_settings_type_hints(b"{}", preset_paths),
                preset_names,
            )
            output.writestr("Metadata/project_settings.config", project_settings_data)
            written.add("Metadata/project_settings.config")
        plate_json_name = f"Metadata/plate_{plate}.json"
        plate_json_data = _build_plate_json(result_path, project_settings_data, header, plate, args.layer_height)
        output.writestr(plate_json_name, plate_json_data)
        written.add(plate_json_name)
        output.writestr(
            "Metadata/model_settings.config",
            _model_settings_xml(plate, template_model_settings_data, written),
        )
        written.add("Metadata/model_settings.config")
        output.writestr("Metadata/slice_info.config", _slice_info_xml(plate, plate_json_data, project_settings_data, stats))
        written.add("Metadata/slice_info.config")
        support_files = {
            "[Content_Types].xml": _content_types_xml(),
            "_rels/.rels": _root_relationships_xml(plate),
            "3D/3dmodel.model": _gcode_3mf_model_xml(template_model_data, plate),
            "Metadata/_rels/model_settings.config.rels": _model_settings_relationships_xml(plate),
            f"Metadata/plate_{plate}.png": rendered_thumbnail_data or _plate_thumbnail_png(plate_json_data, project_settings_data),
        }
        for filename, data in support_files.items():
            if filename not in written:
                output.writestr(filename, data)
                written.add(filename)
        output.writestr(gcode_name, gcode_data)
        output.writestr(md5_name, gcode_md5)

    validation = _validate_gcode_3mf(output_path, plate)
    validation.update(
        {
            "template": str(template_path or ""),
            "template_quality": template_quality,
            "source_gcode": str(gcode_path),
            "thumbnail_source": str(getattr(args, "thumbnail_source", "") or "bbox_fallback") if rendered_thumbnail_data else "bbox_fallback",
            "size": output_path.stat().st_size,
        }
    )
    return validation


def _add_optional_pair(command: list[str], option: str, value: Optional[object]) -> None:
    if value is not None and value != "":
        command.extend([option, str(value)])


def _bambu_config_root() -> Path:
    env = os.environ.get("BAMBU_STUDIO_CONFIG_ROOT")
    if env:
        return Path(env).expanduser()
    if platform.system() == "Windows":
        appdata = os.environ.get("APPDATA") or os.environ.get("LOCALAPPDATA") or ""
        return Path(appdata) / "BambuStudio"
    return Path.home() / "Library" / "Application Support" / "BambuStudio"


def _read_json(path: Path) -> dict[str, object]:
    return json.loads(path.read_text(encoding="utf-8"))


def _find_base_preset(kind: str, inherits: object, child_path: Optional[Path] = None) -> Optional[Path]:
    if not isinstance(inherits, str) or not inherits.strip():
        return None
    inherited_name = inherits.strip().removesuffix(".json")
    if child_path is not None:
        direct = child_path.parent / f"{inherited_name}.json"
        if direct.is_file():
            return direct
    root = _bambu_config_root()
    candidates: list[Path] = []
    for scope in (root / "system", root / "user"):
        if not scope.is_dir():
            continue
        for candidate in scope.rglob(f"{kind}/{inherited_name}.json"):
            candidates.append(candidate)
    if candidates:
        candidates.sort(key=lambda path: ("/system/" not in str(path), str(path)))
        return candidates[0]
    return None


def _find_named_process_preset(name: str) -> Optional[Path]:
    root = _bambu_config_root()
    candidates: list[Path] = []
    for scope in (root / "system", root / "user"):
        folder = scope / "BBL" / "process"
        if folder.is_dir():
            candidate = folder / name
            if candidate.is_file():
                candidates.append(candidate)
    if candidates:
        candidates.sort(key=lambda path: ("/system/" not in str(path), str(path)))
        return candidates[0]
    return None


def _find_named_preset(kind: str, name: str) -> Optional[Path]:
    raw = str(name or "").strip()
    if not raw:
        return None
    path = Path(raw).expanduser()
    if path.is_file():
        return path
    candidates: list[Path] = []
    root = _bambu_config_root()
    wanted = {raw, raw.removesuffix(".json"), raw + ".json"}
    for scope in (root / "system", root / "user"):
        if not scope.is_dir():
            continue
        for folder in scope.rglob(kind):
            if not folder.is_dir():
                continue
            for candidate in folder.glob("*.json"):
                if candidate.name in wanted or candidate.stem in wanted:
                    candidates.append(candidate)
    if candidates:
        candidates.sort(key=lambda item: ("/system/" not in str(item), str(item)))
        return candidates[0]
    return None


def _resolve_preset_reference(value: str, kind: str) -> str:
    path = _find_named_preset(kind, value)
    if path is not None:
        return str(path)
    raise FileNotFoundError(f"{kind} preset was not found by path or name: {value}")


def _resolve_default_process_preset(machine_preset_path: str) -> Optional[str]:
    machine_data, _ = _expanded_preset(Path(machine_preset_path), "machine")
    profile = machine_data.get("default_print_profile")
    if isinstance(profile, str) and profile.strip():
        candidate = _find_named_process_preset(profile.strip() + ".json")
        if candidate is not None:
            return str(candidate)
    return None


def _expanded_preset(path: Path, kind: str, stack: tuple[Path, ...] = ()) -> tuple[dict[str, object], list[Path]]:
    resolved = path.expanduser().resolve()
    if resolved in stack:
        chain = " -> ".join(item.stem for item in stack + (resolved,))
        raise ValueError(f"Circular {kind} preset inheritance: {chain}")
    if len(stack) >= 32:
        raise ValueError(f"{kind} preset inheritance is deeper than 32 levels: {resolved}")
    data = _read_json(resolved)
    merged: dict[str, object] = {}
    chain: list[Path] = []
    base_path = _find_base_preset(kind, data.get("inherits"), resolved)
    if base_path is not None:
        parent, parent_chain = _expanded_preset(base_path, kind, stack + (resolved,))
        merged.update(parent)
        chain.extend(parent_chain)
        chain.append(base_path.resolve())
    merged = _merge_inherited_preset(merged, data)
    return merged, list(dict.fromkeys(chain))


def _merge_inherited_preset(parent: dict[str, object], child: dict[str, object]) -> dict[str, object]:
    merged = dict(parent)
    for key, value in child.items():
        inherited = parent.get(key)
        if isinstance(value, str) and value.strip().casefold() == "nil" and key in parent:
            continue
        if isinstance(value, list) and isinstance(inherited, list) and any(
            isinstance(item, str) and item.strip().casefold() == "nil" for item in value
        ):
            resolved: list[object] = []
            for index, item in enumerate(value):
                if isinstance(item, str) and item.strip().casefold() == "nil" and index < len(inherited):
                    resolved.append(inherited[index])
                else:
                    resolved.append(item)
            merged[key] = resolved
            continue
        merged[key] = value
    return merged


def _string_list(value: object) -> list[str]:
    if isinstance(value, list):
        return [str(item).strip() for item in value if str(item).strip()]
    if isinstance(value, str) and value.strip():
        return [value.strip()]
    return []


def _preset_aliases(path: Path, kind: str) -> tuple[dict[str, object], set[str]]:
    data, chain = _expanded_preset(path, kind)
    aliases = {path.stem, str(data.get("name") or "").strip()}
    for parent in chain:
        parent_data = _read_json(parent)
        aliases.add(parent.stem)
        aliases.add(str(parent_data.get("name") or "").strip())
    return data, {alias.casefold() for alias in aliases if alias}


def _validate_preset_combination(
    machine_path: Optional[Path],
    process_path: Optional[Path],
    filament_paths: list[Path],
) -> list[str]:
    warnings: list[str] = []
    machine_aliases: set[str] = set()
    process_aliases: set[str] = set()
    if machine_path is not None:
        _, machine_aliases = _preset_aliases(machine_path, "machine")
    if process_path is not None:
        process_data, process_aliases = _preset_aliases(process_path, "process")
        compatible = {value.casefold() for value in _string_list(process_data.get("compatible_printers"))}
        if compatible and machine_aliases and compatible.isdisjoint(machine_aliases):
            raise ValueError("Selected process preset is not compatible with the selected printer preset")
        if not compatible and str(process_data.get("compatible_printers_condition") or "").strip():
            warnings.append("Process/printer compatibility uses a condition expression and must be confirmed by Bambu Studio")
    for filament_path in filament_paths:
        filament_data, _ = _preset_aliases(filament_path, "filament")
        label = str(filament_data.get("name") or filament_path.stem)
        compatible_printers = {value.casefold() for value in _string_list(filament_data.get("compatible_printers"))}
        if compatible_printers and machine_aliases and compatible_printers.isdisjoint(machine_aliases):
            raise ValueError(f"Filament preset is not compatible with the selected printer preset: {label}")
        compatible_prints = {value.casefold() for value in _string_list(filament_data.get("compatible_prints"))}
        if compatible_prints and process_aliases and compatible_prints.isdisjoint(process_aliases):
            raise ValueError(f"Filament preset is not compatible with the selected process preset: {label}")
        if not compatible_printers and str(filament_data.get("compatible_printers_condition") or "").strip():
            warnings.append(f"{label}: printer compatibility uses a condition expression")
        if not compatible_prints and str(filament_data.get("compatible_prints_condition") or "").strip():
            warnings.append(f"{label}: process compatibility uses a condition expression")
    return warnings


def _preset_identity_values(path: Path, kind: str) -> list[str]:
    data, chain = _expanded_preset(path, kind)
    values = [path.stem, str(data.get("name") or "").strip(), str(data.get("setting_id") or "").strip()]
    for parent in chain:
        parent_data = _read_json(parent)
        values.extend([parent.stem, str(parent_data.get("name") or "").strip()])
    return list(dict.fromkeys(value for value in values if value))


def _normalize_preset_for_cli(
    path_text: str,
    kind: str,
    work_dir: Path,
    compatibility_overrides: Optional[dict[str, Iterable[str]]] = None,
) -> str:
    path = Path(path_text).expanduser()
    source_data = _read_json(path)
    if source_data.get("type") == kind and not str(source_data.get("inherits") or "").strip() and not compatibility_overrides:
        return str(path)

    # The CLI does not expand preset inheritance by itself, but it still uses
    # the original inheritance link to identify the selected system profile.
    # Keep that identity while materializing every inherited setting required
    # for the build volume, process and filament validation.
    expanded_data, _ = _expanded_preset(path, kind)
    data = dict(expanded_data)
    data["type"] = kind
    if "name" not in data or not data.get("name"):
        data["name"] = path.stem
    if kind == "process" and not _string_list(data.get("compatible_printers")):
        inherited_compatibility = _string_list(expanded_data.get("compatible_printers"))
        if inherited_compatibility:
            data["compatible_printers"] = inherited_compatibility
    for key, values in (compatibility_overrides or {}).items():
        current = _string_list(data.get(key))
        data[key] = list(dict.fromkeys(current + [str(value).strip() for value in values if str(value).strip()]))

    work_dir.mkdir(parents=True, exist_ok=True)
    normalized = work_dir / f"normalized_{kind}_{path.name}"
    normalized.write_text(json.dumps(data, ensure_ascii=False, indent=2), encoding="utf-8")
    return str(normalized)


def _rewrite_3mf_project_settings(source: Path, output_dir: Path, overrides: dict[str, object]) -> Path:
    output_dir.mkdir(parents=True, exist_ok=True)
    target = output_dir / source.name
    with zipfile.ZipFile(source, "r") as src, zipfile.ZipFile(target, "w", zipfile.ZIP_DEFLATED) as dst:
        wrote_project_settings = False
        for item in src.infolist():
            if item.is_dir():
                continue
            data = src.read(item.filename)
            if item.filename == "Metadata/project_settings.config":
                try:
                    payload = json.loads(data.decode("utf-8", errors="replace"))
                except Exception:
                    payload = {}
                if not isinstance(payload, dict):
                    payload = {}
                payload.update(overrides)
                data = json.dumps(payload, ensure_ascii=False, indent=2).encode("utf-8")
                wrote_project_settings = True
            dst.writestr(item, data)
        if not wrote_project_settings:
            dst.writestr("Metadata/project_settings.config", json.dumps(overrides, ensure_ascii=False, indent=2))
    return target


def _build_layer_override_settings(output_dir: Path, layer_height: str) -> Path:
    output_dir.mkdir(parents=True, exist_ok=True)
    path = output_dir / "layer_height_override.json"
    payload = {
        "type": "process",
        "name": "bambu-deck layer override",
        "from": "User",
        "instantiation": "true",
        "layer_height": layer_height,
        "initial_layer_print_height": layer_height,
    }
    path.write_text(json.dumps(payload, ensure_ascii=False, indent=2), encoding="utf-8")
    return path


def _slice_setting_value(raw: str) -> object:
    text = str(raw).strip()
    if text == "":
        return ""
    if text.startswith("[") or text.startswith("{"):
        try:
            return json.loads(text)
        except Exception:
            pass
    return text


def _slice_setting_overrides(values: Optional[Iterable[str]]) -> dict[str, object]:
    overrides: dict[str, object] = {}
    for item in values or []:
        text = str(item or "").strip()
        if not text or "=" not in text:
            continue
        key, value = text.split("=", 1)
        key = key.strip()
        if not key:
            continue
        overrides[key] = _slice_setting_value(value)
    return overrides


def _merge_process_settings(output_dir: Path, settings: Iterable[str], overrides: dict[str, object]) -> list[str]:
    paths = _split_semicolon_values(settings)
    process_indices: list[int] = []
    process_payload: dict[str, object] = {}
    for index, path_text in enumerate(paths):
        try:
            payload = _read_json(Path(path_text))
        except Exception:
            continue
        if str(payload.get("type") or "").strip().lower() != "process":
            continue
        process_indices.append(index)
        if not process_payload:
            process_payload = payload
    if len(process_indices) > 1:
        raise ValueError("Multiple process preset files were supplied; select only one process preset")

    output_dir.mkdir(parents=True, exist_ok=True)
    process_name = str(process_payload.get("name") or "").strip()
    if process_payload and str(process_payload.get("from") or "").strip().casefold() == "system" and process_name:
        merged: dict[str, object] = {
            "type": "process",
            "name": f"{process_name} (bambu-deck)",
            "from": "User",
            "instantiation": "true",
            "inherits": process_name,
        }
        for key in ("compatible_printers", "compatible_printers_condition"):
            if key in process_payload:
                merged[key] = process_payload[key]
    else:
        merged = dict(process_payload)
    merged.update(overrides)
    merged["type"] = "process"
    merged["name"] = str(merged.get("name") or "bambu-deck process")
    merged["from"] = "User"
    merged["instantiation"] = "true"
    path = output_dir / "merged_process_settings.json"
    path.write_text(json.dumps(merged, ensure_ascii=False, indent=2), encoding="utf-8")
    if process_indices:
        paths[process_indices[0]] = str(path)
    else:
        paths.append(str(path))
    return paths


def _prepare_inputs_and_settings(args: argparse.Namespace, work_dir: Path) -> None:
    overrides = _slice_setting_overrides(getattr(args, "slice_settings", None))
    if args.layer_height:
        overrides["layer_height"] = str(args.layer_height)
        overrides["initial_layer_print_height"] = str(args.layer_height)
    updated_inputs: list[str] = []
    has_3mf_input = False
    needs_override_profile = bool(args.assemble_list)
    for item in args.inputs:
        path = Path(item)
        name_lower = path.name.lower()
        if path.suffix.lower() == ".3mf" or name_lower.endswith(".gcode.3mf"):
            has_3mf_input = True
            updated_inputs.append(str(_rewrite_3mf_project_settings(path, work_dir, overrides)) if overrides else str(path))
        else:
            needs_override_profile = True
            updated_inputs.append(str(path))
    args.inputs = updated_inputs

    if needs_override_profile and overrides:
        args.load_settings = _merge_process_settings(work_dir, args.load_settings or [], overrides)


def build_command(args: argparse.Namespace) -> list[str]:
    command = [_resolve_bambu_studio_bin(args.bambu_studio_bin)]
    command.extend(["--outputdir", str(args.output_dir)])
    if args.slice is not None:
        command.extend(["--slice", str(args.slice)])

    settings = _ensure_existing_files(_split_semicolon_values(args.load_settings), "settings")
    if settings:
        command.extend(["--load-settings", ";".join(settings)])

    filaments = _ensure_existing_files(_split_semicolon_values(args.load_filaments), "filament")
    if filaments:
        command.extend(["--load-filaments", ";".join(filaments)])

    _add_optional_pair(command, "--load-assemble-list", args.assemble_list)
    _add_optional_pair(command, "--load-defaultfila", args.load_defaultfila)
    _add_optional_pair(command, "--export-3mf", args.export_3mf)
    _add_optional_pair(command, "--export-png", args.export_png)
    if args.export_png is not None:
        _add_optional_pair(command, "--camera-view", args.camera_view)
    _add_optional_pair(command, "--export-slicedata", args.export_slicedata)
    _add_optional_pair(command, "--arrange", args.arrange)
    _add_optional_pair(command, "--orient", args.orient)
    _add_optional_pair(command, "--scale", args.scale)
    _add_optional_pair(command, "--rotate", args.rotate)
    _add_optional_pair(command, "--rotate-x", args.rotate_x)
    _add_optional_pair(command, "--rotate-y", args.rotate_y)
    _add_optional_pair(command, "--repetitions", args.repetitions)
    _add_optional_pair(command, "--mstpp", args.mstpp)
    _add_optional_pair(command, "--mtcpp", args.mtcpp)
    _add_optional_pair(command, "--debug", args.debug)

    if args.allow_newer_file is not None:
        command.extend(["--allow-newer-file", args.allow_newer_file])
    if args.enable_timelapse:
        command.append("--enable-timelapse")
    if args.no_check:
        command.append("--no-check")
    if args.info:
        command.append("--info")
    if args.extra_args:
        command.extend(args.extra_args)
    command.extend(args.inputs)
    return command


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description="Slice 3MF/STL files by wrapping Bambu Studio CLI.",
        formatter_class=argparse.ArgumentDefaultsHelpFormatter,
    )
    parser.add_argument("--bambu-studio-bin", help="Path to Bambu Studio CLI binary.")
    parser.add_argument(
        "--input",
        dest="inputs",
        action="append",
        type=lambda value: _existing_file(value, "input"),
        help="Input model/project file. Repeat for multiple files.",
    )
    parser.add_argument("--output-dir", required=True, type=Path, help="Directory for generated files.")
    parser.add_argument("--package-plate", type=int, help="Original workspace plate number for a single-bed export.")
    parser.add_argument("--slice", default="0", help="Plate to slice: 0 for all plates, or plate index.")
    parser.add_argument("--export-3mf", help="Export project as a 3MF file name/path.")
    parser.add_argument("--export-png", help="Export plate png: 0 for all plates, or plate index.")
    parser.add_argument("--camera-view", default="0", help="Camera view for exported PNG; 0 is isometric.")
    parser.add_argument("--export-slicedata", help="Export slicing data to this directory.")
    parser.add_argument("--template-3mf", type=lambda value: _existing_file(value, "template 3MF"), help="Optional 3MF template for packaging. If omitted, the first 3MF input is used and missing plate metadata is synthesized.")
    parser.add_argument("--package-gcode-3mf", help="After slicing, write a printer-compatible .gcode.3mf package.")
    parser.add_argument("--thumbnail-png", type=lambda value: _existing_file(value, "thumbnail PNG"), help="Use this PNG as the packaged target-plate thumbnail.")
    parser.add_argument("--assemble-list", type=lambda value: _existing_file(value, "assemble list"), help="Orca/Bambu assemble-list JSON. When provided, no positional input files are passed to the CLI.")
    parser.add_argument("--machine-preset", dest="machine_preset", help="Printer preset JSON path or preset name. Alias for load-settings.")
    parser.add_argument("--process-preset", dest="process_preset", help="Process preset JSON path or preset name. Alias for load-settings.")
    parser.add_argument("--filament-preset", dest="filament_preset", action="append", help="Filament preset JSON path or preset name. Repeat for multiple filaments.")
    parser.add_argument("--layer-height", help="Override layer height, for example 0.16 or 0.20.")
    parser.add_argument("--slice-setting", dest="slice_settings", action="append", help="Override one slicing setting as key=value. Repeat for multiple settings.")
    parser.add_argument(
        "--load-settings",
        action="append",
        help="Raw Bambu Studio settings JSON path(s). Repeat or separate with semicolons.",
    )
    parser.add_argument(
        "--load-filaments",
        action="append",
        help="Raw Bambu Studio filament JSON path(s). Repeat or separate with semicolons.",
    )
    parser.add_argument("--load-defaultfila", help="Bambu Studio --load-defaultfila option.")
    parser.add_argument("--arrange", help="Arrange option: 0 disable, 1 enable, others auto.")
    parser.add_argument("--orient", help="Orient option: 0 disable, 1 enable, others auto.")
    parser.add_argument("--scale", help="Scale factor.")
    parser.add_argument("--rotate", help="Rotation angle around Z axis.")
    parser.add_argument("--rotate-x", help="Rotation angle around X axis.")
    parser.add_argument("--rotate-y", help="Rotation angle around Y axis.")
    parser.add_argument("--repetitions", help="Repetition count.")
    parser.add_argument("--mstpp", help="Maximum slicing time per plate in seconds.")
    parser.add_argument("--mtcpp", help="Maximum triangle count per plate.")
    parser.add_argument("--debug", help="Bambu Studio debug level.")
    parser.add_argument("--allow-newer-file", help="Allow newer 3MF version option.")
    parser.add_argument("--enable-timelapse", action="store_true", help="Enable timelapse slicing flag.")
    parser.add_argument("--no-check", action="store_true", help="Disable validity checks.")
    parser.add_argument("--info", action="store_true", help="Output model information instead of slicing.")
    parser.add_argument(
        "--extra-arg",
        dest="extra_args",
        action="append",
        help="Raw extra CLI argument for Bambu Studio. Repeat for option and value separately.",
    )
    parser.add_argument("--timeout", type=int, default=0, help="Timeout in seconds, 0 means no timeout.")
    return parser.parse_args(argv)


def _slice_failure(output_dir: Path, plate: str, exit_code: int) -> str:
    try:
        result = json.loads((output_dir / "result.json").read_text(encoding="utf-8"))
    except (OSError, ValueError):
        result = None
    if not isinstance(result, dict):
        result = {}
    code = result.get("return_code", exit_code)
    message = str(result.get("error_string") or "请查看切片日志").strip()
    for item in result.get("sliced_plates") or []:
        if isinstance(item, dict) and item.get("warning_message"):
            message = str(item["warning_message"]).strip()
            break
    if str(code) == "-50":
        message = "打印盘为空或没有完整位于打印范围内的模型，请检查模型位置和打印机预设"
    return f"第 {plate} 盘切片失败（Bambu Studio {code}）：{message}"


def main(argv: list[str]) -> int:
    temp_dir: Optional[tempfile.TemporaryDirectory[str]] = None
    try:
        args = parse_args(argv)
        if args.package_plate is not None and (args.package_plate < 1 or args.slice != "1" or not args.package_gcode_3mf):
            raise ValueError("--package-plate requires a positive plate number, --slice 1 and --package-gcode-3mf")
        if not args.inputs and not args.assemble_list:
            raise ValueError("At least one --input or --assemble-list is required.")
        args.output_dir = args.output_dir.expanduser()
        args.output_dir.mkdir(parents=True, exist_ok=True)
        temp_dir = tempfile.TemporaryDirectory(prefix="bambu_studio_slice_", dir="/private/tmp" if sys.platform == "darwin" else None)
        work_dir = Path(temp_dir.name)

        args.inputs = list(args.inputs or [])
        args.original_inputs = list(args.inputs)
        args.load_settings = list(args.load_settings or [])
        args.load_filaments = list(args.load_filaments or [])

        preset_work_dir = work_dir / "presets"
        machine_preset_path: Optional[Path] = None
        process_preset_path: Optional[Path] = None
        filament_preset_paths: list[Path] = []
        if args.machine_preset:
            machine_preset_path = Path(_resolve_preset_reference(args.machine_preset, "machine"))
            if not args.process_preset:
                default_process = _resolve_default_process_preset(str(machine_preset_path))
                if default_process:
                    args.process_preset = default_process
        if args.process_preset:
            process_preset_path = Path(_resolve_preset_reference(args.process_preset, "process"))
        for filament_preset in args.filament_preset or []:
            filament_path = Path(_resolve_preset_reference(filament_preset, "filament"))
            filament_preset_paths.append(filament_path)
        compatibility_warnings = _validate_preset_combination(machine_preset_path, process_preset_path, filament_preset_paths)

        if machine_preset_path:
            args.load_settings.append(_normalize_preset_for_cli(str(machine_preset_path), "machine", preset_work_dir))
        if process_preset_path:
            args.load_settings.append(_normalize_preset_for_cli(str(process_preset_path), "process", preset_work_dir))
        for filament_path in filament_preset_paths:
            args.load_filaments.append(_normalize_preset_for_cli(str(filament_path), "filament", preset_work_dir))

        _prepare_inputs_and_settings(args, work_dir)

        if args.thumbnail_png:
            args.rendered_thumbnail_path = args.thumbnail_png
            args.thumbnail_source = "workspace"

        requested_export_png = args.export_png
        if args.slice is not None and requested_export_png is not None:
            args.export_png = None
        command = build_command(args)
        completed = subprocess.run(
            command,
            cwd=str(args.output_dir),
            text=True,
            capture_output=True,
            timeout=args.timeout or None,
            check=False,
        )
        thumbnail_render = None
        if completed.returncode == 0 and requested_export_png is not None:
            before_png = {path: path.stat().st_mtime_ns for path in args.output_dir.glob("*.png")}
            render_args = argparse.Namespace(**vars(args))
            render_args.slice = None
            render_args.export_png = requested_export_png
            render_args.export_3mf = None
            render_args.export_slicedata = None
            render_args.info = False
            render_command = build_command(render_args)
            render_completed = subprocess.run(
                render_command,
                cwd=str(args.output_dir),
                text=True,
                capture_output=True,
                timeout=args.timeout or None,
                check=False,
            )
            rendered_candidates = [
                path
                for path in args.output_dir.glob("*.png")
                if path not in before_png or path.stat().st_mtime_ns != before_png[path]
            ]
            rendered_path = max(rendered_candidates, key=lambda path: path.stat().st_mtime_ns) if rendered_candidates else None
            if rendered_path is not None:
                args.rendered_thumbnail_path = str(rendered_path)
                args.thumbnail_source = "bambu_studio"
            thumbnail_render = {
                "ok": render_completed.returncode == 0 and rendered_path is not None,
                "command": render_command,
                "returncode": render_completed.returncode,
                "stdout": render_completed.stdout,
                "stderr": render_completed.stderr,
                "path": str(rendered_path or ""),
            }
        packaged = None
        if completed.returncode == 0:
            packaged = _package_gcode_3mf(args)
        result = {
            "ok": completed.returncode == 0,
            "command": command,
            "returncode": completed.returncode,
            "stdout": completed.stdout,
            "stderr": completed.stderr,
            "output_dir": str(args.output_dir),
            "outputs": _collect_outputs(args.output_dir),
            "thumbnail_render": thumbnail_render,
            "packaged_gcode_3mf": packaged,
            "compatibility_warnings": compatibility_warnings,
        }
        if completed.returncode != 0:
            result["error"] = _slice_failure(args.output_dir, str(args.package_plate or args.slice), completed.returncode)
        print(json.dumps(result, ensure_ascii=False, indent=2))
        return 0 if completed.returncode == 0 else completed.returncode
    except Exception as exc:
        print(json.dumps({"ok": False, "error": str(exc), "error_type": exc.__class__.__name__}, ensure_ascii=False, indent=2), file=sys.stderr)
        return 2
    finally:
        if temp_dir is not None:
            temp_dir.cleanup()


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
