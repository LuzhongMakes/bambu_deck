#!/usr/bin/env python3
from __future__ import annotations

import argparse
import hashlib
import json
import math
import re
import struct
import subprocess
import sys
import zipfile
import xml.etree.ElementTree as ET
from pathlib import Path
from typing import Any, Optional


THREE_MF_CORE_NS = "http://schemas.microsoft.com/3dmanufacturing/core/2015/02"
THREE_MF_PRODUCTION_NS = "http://schemas.microsoft.com/3dmanufacturing/production/2015/06"
THREE_MF_BAMBU_NS = "http://schemas.bambulab.com/package/2021"
ET.register_namespace("", THREE_MF_CORE_NS)
ET.register_namespace("p", THREE_MF_PRODUCTION_NS)
ET.register_namespace("BambuStudio", THREE_MF_BAMBU_NS)


def _read_manifest(path: Path) -> dict[str, Any]:
    payload = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(payload, dict):
        raise ValueError("manifest 必须是 JSON 对象")
    if payload.get("schema") != "bambu-deck.slicer-draft.v1":
        raise ValueError("manifest schema 不匹配")
    return payload


def _target_plate_index(target_plate: str) -> int:
    raw = str(target_plate or "plate_1").replace("plate_", "", 1)
    return int(raw) if raw.isdigit() and int(raw) > 0 else 1


def _target_plate_instance_ids(manifest: dict[str, Any], target_plate: str) -> list[str]:
    plates = manifest.get("plates") if isinstance(manifest.get("plates"), list) else []
    instances = manifest.get("instances") if isinstance(manifest.get("instances"), dict) else {}
    target_plate_id = str(target_plate or "plate_1")
    known_plate = False
    result: list[str] = []
    seen: set[str] = set()
    for plate in plates:
        if not isinstance(plate, dict):
            continue
        if str(plate.get("id") or "") != target_plate_id:
            continue
        known_plate = True
        for item in plate.get("objects") if isinstance(plate.get("objects"), list) else []:
            instance_id = str(item or "")
            instance = instances.get(instance_id)
            assigned_plate = str(instance.get("plate_id") or "") if isinstance(instance, dict) else ""
            if assigned_plate and assigned_plate != target_plate_id:
                continue
            if instance_id and instance_id not in seen:
                seen.add(instance_id)
                result.append(instance_id)
    if plates and not known_plate:
        raise ValueError(f"目标盘不存在: {target_plate_id}")
    for instance_id, instance in instances.items():
        if not isinstance(instance, dict):
            continue
        if str(instance.get("plate_id") or "") != target_plate_id:
            continue
        key = str(instance_id)
        if key and key not in seen:
            seen.add(key)
            result.append(key)
    return result


def _selected_source_paths(manifest: dict[str, Any], target_plate: str) -> tuple[list[Path], list[str]]:
    instance_ids = _target_plate_instance_ids(manifest, target_plate)
    if not instance_ids:
        raise ValueError("目标盘没有可切片模型，请先把模型放到当前盘")
    instances = manifest.get("instances") if isinstance(manifest.get("instances"), dict) else {}
    source_by_id: dict[str, dict[str, Any]] = {}
    for item in manifest.get("sources") if isinstance(manifest.get("sources"), list) else []:
        if isinstance(item, dict):
            source_by_id[str(item.get("id") or "")] = item
    result: list[Path] = []
    seen_paths: set[str] = set()
    for instance_id in instance_ids:
        instance = instances.get(instance_id)
        if not isinstance(instance, dict):
            continue
        if instance.get("visible") is False:
            continue
        source = source_by_id.get(str(instance.get("source_id") or ""))
        if not source:
            continue
        path = Path(str(source.get("path") or ""))
        if path.is_file() and str(path) not in seen_paths:
            seen_paths.add(str(path))
            result.append(path)
    if not result:
        raise ValueError("目标盘模型源文件不存在或不可读取")
    return result, instance_ids


def _selected_instance_records(manifest: dict[str, Any], target_plate: str) -> list[dict[str, Any]]:
    instance_ids = _target_plate_instance_ids(manifest, target_plate)
    if not instance_ids:
        raise ValueError("目标盘没有可切片模型，请先把模型放到当前盘")
    instances = manifest.get("instances") if isinstance(manifest.get("instances"), dict) else {}
    source_by_id: dict[str, dict[str, Any]] = {}
    for item in manifest.get("sources") if isinstance(manifest.get("sources"), list) else []:
        if isinstance(item, dict):
            source_by_id[str(item.get("id") or "")] = item
    records: list[dict[str, Any]] = []
    for instance_id in instance_ids:
        instance = instances.get(instance_id)
        if not isinstance(instance, dict):
            continue
        if instance.get("visible") is False:
            continue
        source = source_by_id.get(str(instance.get("source_id") or ""))
        if not source:
            continue
        path = Path(str(source.get("path") or ""))
        if not path.is_file():
            continue
        records.append({"id": instance_id, "instance": instance, "source": source, "path": path})
    if not records:
        raise ValueError("目标盘模型源文件不存在或不可读取")
    return records


def _validate_manifest_for_plate(manifest: dict[str, Any], target_plate: str) -> None:
    params = manifest.get("slice_params") if isinstance(manifest.get("slice_params"), dict) else {}
    layer_text = str(params.get("layer_height") or "0.20").strip()
    try:
        layer_height = float(layer_text)
    except ValueError as exc:
        raise ValueError("层高必须是数字，例如 0.20") from exc
    if not math.isfinite(layer_height) or layer_height <= 0 or layer_height > 2:
        raise ValueError("层高必须大于 0 且不超过 2 mm")
    infill_text = str(params.get("infill_sparse_density") or "").strip()
    if infill_text:
        try:
            infill = float(infill_text[:-1] if infill_text.endswith("%") else infill_text)
        except ValueError as exc:
            raise ValueError("填充比例必须是 0% 到 100%") from exc
        if not math.isfinite(infill) or infill < 0 or infill > 100:
            raise ValueError("填充比例必须是 0% 到 100%")
    brim_type = str(params.get("brim_type") or "auto").strip().lower()
    if brim_type not in {"auto", "auto_brim", "brim_ears", "painted", "outer_only", "inner_only", "outer_and_inner", "no_brim"}:
        raise ValueError(f"不支持的裙边类型: {brim_type}")
    print_sequence = str(params.get("print_sequence") or "by_layer").strip().lower()
    if print_sequence not in {"by_layer", "by_object", "by layer", "by object"}:
        raise ValueError(f"不支持的打印顺序: {print_sequence}")
    support_type = str(params.get("support_type") or "tree(auto)").strip().lower()
    if support_type not in {"normal(auto)", "tree(auto)", "normal(manual)", "tree(manual)"}:
        raise ValueError(f"不支持的支撑类型: {support_type}")

    instances = manifest.get("instances") if isinstance(manifest.get("instances"), dict) else {}
    for instance_id in _target_plate_instance_ids(manifest, target_plate):
        instance = instances.get(instance_id)
        if not isinstance(instance, dict) or instance.get("visible") is False:
            continue
        try:
            filament_index = int(instance.get("filament_index", 0))
        except (TypeError, ValueError) as exc:
            raise ValueError(f"实例 {instance_id} 的耗材通道无效") from exc
        if filament_index < 0 or filament_index > 15:
            raise ValueError(f"实例 {instance_id} 的耗材通道必须在 0 到 15 之间")
        transform = instance.get("transform") if isinstance(instance.get("transform"), dict) else {}
        for key, fallback in (("position", 0.0), ("rotation", 0.0), ("scale", 1.0)):
            values = transform.get(key) if isinstance(transform, dict) else None
            if not isinstance(values, list) or len(values) < 3:
                values = [fallback, fallback, fallback]
            for value in values[:3]:
                try:
                    numeric = float(value)
                except (TypeError, ValueError) as exc:
                    raise ValueError(f"实例 {instance_id} 的 {key} 变换必须是数字") from exc
                if not math.isfinite(numeric):
                    raise ValueError(f"实例 {instance_id} 的 {key} 变换必须是有限数字")
                if key == "scale" and numeric <= 0:
                    raise ValueError(f"实例 {instance_id} 的缩放值必须大于 0")


def _number_list(value: Any, default: list[float]) -> list[float]:
    if not isinstance(value, list):
        return list(default)
    result = list(default)
    for index in range(min(len(value), len(result))):
        try:
            result[index] = float(value[index])
        except (TypeError, ValueError):
            pass
    return result


def _transform_lists(instance: dict[str, Any]) -> tuple[list[float], list[float]]:
    transform = instance.get("transform") if isinstance(instance.get("transform"), dict) else {}
    rotation = _number_list(transform.get("rotation") if isinstance(transform, dict) else None, [0.0, 0.0, 0.0])
    scale = _number_list(transform.get("scale") if isinstance(transform, dict) else None, [1.0, 1.0, 1.0])
    return rotation, scale


def _needs_mesh_transform(instance: dict[str, Any]) -> bool:
    rotation, scale = _transform_lists(instance)
    return any(abs(item) > 1e-9 for item in rotation) or any(abs(item - 1.0) > 1e-9 for item in scale)


def _rotate_point(point: tuple[float, float, float], rotation: list[float]) -> tuple[float, float, float]:
    x, y, z = point
    rx, ry, rz = [math.radians(value) for value in rotation]
    # THREE.Euler(..., "XYZ") applies the Z axis first to a point.
    if abs(rz) > 1e-12:
        cos_v, sin_v = math.cos(rz), math.sin(rz)
        x, y = x * cos_v - y * sin_v, x * sin_v + y * cos_v
    if abs(ry) > 1e-12:
        cos_v, sin_v = math.cos(ry), math.sin(ry)
        x, z = x * cos_v + z * sin_v, -x * sin_v + z * cos_v
    if abs(rx) > 1e-12:
        cos_v, sin_v = math.cos(rx), math.sin(rx)
        y, z = y * cos_v - z * sin_v, y * sin_v + z * cos_v
    return x, y, z


def _transform_point(point: tuple[float, float, float], rotation: list[float], scale: list[float]) -> tuple[float, float, float]:
    scaled = (point[0] * scale[0], point[1] * scale[1], point[2] * scale[2])
    return _rotate_point(scaled, rotation)


def _format_float(value: float) -> str:
    if abs(value) < 1e-9:
        value = 0.0
    return f"{value:.6f}".rstrip("0").rstrip(".") or "0"


def _transform_ascii_stl(text: str, rotation: list[float], scale: list[float]) -> str:
    result: list[str] = []
    for line in text.splitlines(keepends=True):
        newline = ""
        body = line
        if body.endswith("\r\n"):
            body, newline = body[:-2], "\r\n"
        elif body.endswith("\n"):
            body, newline = body[:-1], "\n"
        match = re.match(r"^(\s*vertex\s+)([-+0-9.eE]+)\s+([-+0-9.eE]+)\s+([-+0-9.eE]+)(.*)$", body)
        if not match:
            result.append(line)
            continue
        point = (float(match.group(2)), float(match.group(3)), float(match.group(4)))
        x, y, z = _transform_point(point, rotation, scale)
        result.append(f"{match.group(1)}{_format_float(x)} {_format_float(y)} {_format_float(z)}{match.group(5)}{newline}")
    return "".join(result)


def _normalized_mesh_offset(points: list[tuple[float, float, float]]) -> tuple[float, float, float]:
    if not points:
        return 0.0, 0.0, 0.0
    xs = [point[0] for point in points]
    ys = [point[1] for point in points]
    zs = [point[2] for point in points]
    return (min(xs) + max(xs)) / 2, (min(ys) + max(ys)) / 2, min(zs)


def _normalize_ascii_stl(text: str) -> str:
    pattern = re.compile(r"^(\s*vertex\s+)([-+0-9.eE]+)\s+([-+0-9.eE]+)\s+([-+0-9.eE]+)(.*)$")
    lines = text.splitlines(keepends=True)
    points: list[tuple[float, float, float]] = []
    for line in lines:
        match = pattern.match(line.rstrip("\r\n"))
        if match:
            points.append((float(match.group(2)), float(match.group(3)), float(match.group(4))))
    offset_x, offset_y, offset_z = _normalized_mesh_offset(points)
    result: list[str] = []
    for line in lines:
        newline = "\r\n" if line.endswith("\r\n") else "\n" if line.endswith("\n") else ""
        match = pattern.match(line.rstrip("\r\n"))
        if not match:
            result.append(line)
            continue
        result.append(
            f"{match.group(1)}{_format_float(float(match.group(2)) - offset_x)} "
            f"{_format_float(float(match.group(3)) - offset_y)} "
            f"{_format_float(float(match.group(4)) - offset_z)}{match.group(5)}{newline}"
        )
    return "".join(result)


def _transform_binary_stl(raw: bytes, rotation: list[float], scale: list[float]) -> bytes:
    if len(raw) < 84:
        raise ValueError("二进制 STL 文件不完整")
    header = raw[:80]
    count = struct.unpack_from("<I", raw, 80)[0]
    expected = 84 + count * 50
    if len(raw) < expected:
        raise ValueError("二进制 STL 三角面数据不完整")
    output = bytearray()
    output.extend(header)
    output.extend(struct.pack("<I", count))
    offset = 84
    for _ in range(count):
        normal = struct.unpack_from("<3f", raw, offset)
        vertices = [
            struct.unpack_from("<3f", raw, offset + 12),
            struct.unpack_from("<3f", raw, offset + 24),
            struct.unpack_from("<3f", raw, offset + 36),
        ]
        attr = raw[offset + 48 : offset + 50]
        rotated_normal = _rotate_point((float(normal[0]), float(normal[1]), float(normal[2])), rotation)
        output.extend(struct.pack("<3f", *rotated_normal))
        for vertex in vertices:
            output.extend(struct.pack("<3f", *_transform_point((float(vertex[0]), float(vertex[1]), float(vertex[2])), rotation, scale)))
        output.extend(attr)
        offset += 50
    return bytes(output)


def _normalize_binary_stl(raw: bytes) -> bytes:
    if len(raw) < 84:
        raise ValueError("二进制 STL 文件不完整")
    count = struct.unpack_from("<I", raw, 80)[0]
    expected = 84 + count * 50
    if len(raw) < expected:
        raise ValueError("二进制 STL 三角面数据不完整")
    points: list[tuple[float, float, float]] = []
    for facet_index in range(count):
        offset = 84 + facet_index * 50
        points.extend(
            tuple(float(value) for value in struct.unpack_from("<3f", raw, offset + vertex_offset))
            for vertex_offset in (12, 24, 36)
        )
    offset_x, offset_y, offset_z = _normalized_mesh_offset(points)
    output = bytearray(raw)
    for facet_index in range(count):
        offset = 84 + facet_index * 50
        for vertex_offset in (12, 24, 36):
            x, y, z = struct.unpack_from("<3f", raw, offset + vertex_offset)
            struct.pack_into("<3f", output, offset + vertex_offset, x - offset_x, y - offset_y, z - offset_z)
    return bytes(output)


def _transform_stl_file(source: Path, target: Path, rotation: list[float], scale: list[float]) -> None:
    raw = source.read_bytes()
    is_ascii = raw[:5].lower() == b"solid"
    if is_ascii:
        try:
            transformed = _transform_ascii_stl(raw.decode("utf-8"), rotation, scale)
            target.write_text(_normalize_ascii_stl(transformed), encoding="utf-8")
            return
        except UnicodeDecodeError:
            pass
    target.write_bytes(_normalize_binary_stl(_transform_binary_stl(raw, rotation, scale)))


def _transform_obj_file(source: Path, target: Path, rotation: list[float], scale: list[float]) -> None:
    transformed_lines: list[tuple[str, Optional[tuple[float, float, float]], str, str]] = []
    points: list[tuple[float, float, float]] = []
    for line in source.read_text(encoding="utf-8", errors="replace").splitlines(keepends=True):
        newline = ""
        body = line
        if body.endswith("\r\n"):
            body, newline = body[:-2], "\r\n"
        elif body.endswith("\n"):
            body, newline = body[:-1], "\n"
        match = re.match(r"^(\s*v\s+)([-+0-9.eE]+)\s+([-+0-9.eE]+)\s+([-+0-9.eE]+)(.*)$", body)
        if not match:
            transformed_lines.append((line, None, "", ""))
            continue
        point = (float(match.group(2)), float(match.group(3)), float(match.group(4)))
        x, y, z = _transform_point(point, rotation, scale)
        transformed = (x, y, z)
        points.append(transformed)
        transformed_lines.append((match.group(1), transformed, match.group(5), newline))
    offset_x, offset_y, offset_z = _normalized_mesh_offset(points)
    lines: list[str] = []
    for prefix, point, suffix, newline in transformed_lines:
        if point is None:
            lines.append(prefix)
            continue
        lines.append(
            f"{prefix}{_format_float(point[0] - offset_x)} {_format_float(point[1] - offset_y)} "
            f"{_format_float(point[2] - offset_z)}{suffix}{newline}"
        )
    target.write_text("".join(lines), encoding="utf-8")


def _prepare_record_meshes(job_dir: Path, records: list[dict[str, Any]]) -> list[dict[str, Any]]:
    transform_root = job_dir / "transformed"
    prepared: list[dict[str, Any]] = []
    for record in records:
        next_record = dict(record)
        instance = record["instance"]
        path = record["path"]
        if isinstance(path, Path) and path.suffix.lower() in {".stl", ".obj"}:
            rotation, scale = _transform_lists(instance)
            suffix = path.suffix.lower()
            safe_id = re.sub(r"[^A-Za-z0-9_.-]+", "_", str(record["id"]))
            target = transform_root / f"{safe_id}{suffix}"
            target.parent.mkdir(parents=True, exist_ok=True)
            if suffix == ".stl":
                _transform_stl_file(path, target, rotation, scale)
            else:
                _transform_obj_file(path, target, rotation, scale)
            next_record["original_path"] = path
            next_record["path"] = target
            next_record["mesh_transform"] = {"rotation": rotation, "scale": scale, "normalized": True}
        prepared.append(next_record)
    return prepared


def _xml_local_name(tag: str) -> str:
    return tag.rsplit("}", 1)[-1] if "}" in tag else tag


def _xml_child(node: ET.Element, local_name: str) -> Optional[ET.Element]:
    return next((child for child in list(node) if _xml_local_name(child.tag) == local_name), None)


def _xml_metadata(node: ET.Element) -> dict[str, str]:
    result: dict[str, str] = {}
    for child in list(node):
        if _xml_local_name(child.tag) != "metadata":
            continue
        key = str(child.attrib.get("key") or "").strip()
        if key:
            result[key] = str(child.attrib.get("value") or "")
    return result


def _set_xml_metadata(node: ET.Element, key: str, value: str) -> None:
    for child in list(node):
        if _xml_local_name(child.tag) == "metadata" and str(child.attrib.get("key") or "") == key:
            child.set("value", value)
            return
    ET.SubElement(node, "metadata", {"key": key, "value": value})


def _matrix_values(raw: Any) -> list[float]:
    if isinstance(raw, str):
        values = raw.replace(",", " ").split()
    elif isinstance(raw, list):
        values = raw
    else:
        values = []
    parsed: list[float] = []
    for value in values:
        try:
            parsed.append(float(value))
        except (TypeError, ValueError):
            return [1.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 0.0]
    if len(parsed) == 12:
        return parsed
    if len(parsed) == 16:
        return [parsed[0], parsed[1], parsed[2], parsed[4], parsed[5], parsed[6], parsed[8], parsed[9], parsed[10], parsed[12], parsed[13], parsed[14]]
    return [1.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 0.0]


def _multiply_matrix3(left: list[list[float]], right: list[list[float]]) -> list[list[float]]:
    return [
        [sum(left[row][index] * right[index][column] for index in range(3)) for column in range(3)]
        for row in range(3)
    ]


def _user_transform_matrix(instance: dict[str, Any]) -> list[list[float]]:
    rotation, scale = _transform_lists(instance)
    return [list(_transform_point(axis, rotation, scale)) for axis in ((1.0, 0.0, 0.0), (0.0, 1.0, 0.0), (0.0, 0.0, 1.0))]


def _instance_position_delta(manifest: dict[str, Any], instance: dict[str, Any], source_matrix_raw: Any = None) -> list[float]:
    build_volume = manifest.get("build_volume") if isinstance(manifest.get("build_volume"), dict) else {}
    width = float(build_volume.get("width") or 256)
    depth = float(build_volume.get("depth") or 256)
    center = _number_list(build_volume.get("center"), [width / 2, depth / 2])
    source_transform = instance.get("source_transform") if isinstance(instance.get("source_transform"), dict) else {}
    source_matrix_value = source_transform.get("matrix") if isinstance(source_transform, dict) else None
    has_source_matrix = isinstance(source_matrix_value, (list, str)) and bool(source_matrix_value)
    source_matrix = _matrix_values(source_matrix_value if has_source_matrix else source_matrix_raw)
    source_position_value = source_transform.get("position") if isinstance(source_transform, dict) else None
    source_position = _number_list(
        source_position_value if isinstance(source_position_value, list) else None,
        [source_matrix[9], source_matrix[10], source_matrix[11]],
    )
    transform = instance.get("transform") if isinstance(instance.get("transform"), dict) else {}
    position = _number_list(transform.get("position") if isinstance(transform, dict) else None, [0.0, 0.0, 0.0])
    target_position = [center[0] + position[0], center[1] + position[1], source_position[2] + position[2]]
    return [target_position[index] - source_position[index] for index in range(3)]


def _updated_3mf_matrix(raw: Any, instance: dict[str, Any], delta: list[float]) -> list[float]:
    source = _matrix_values(raw)
    source_linear = [source[0:3], source[3:6], source[6:9]]
    user_linear = _user_transform_matrix(instance)
    linear = _multiply_matrix3(source_linear, user_linear)
    return [
        *linear[0],
        *linear[1],
        *linear[2],
        source[9] + delta[0],
        source[10] + delta[1],
        source[11] + delta[2],
    ]


def _matrix_text(values: list[float]) -> str:
    return " ".join(_format_float(value) for value in values)


def _prepare_3mf_model_settings(
    raw: Optional[bytes],
    manifest: dict[str, Any],
    target_plate: str,
    selected: list[dict[str, Any]],
) -> bytes:
    root = ET.fromstring(raw) if raw else ET.Element("config")
    target_index = _target_plate_index(target_plate)
    plates = [child for child in list(root) if _xml_local_name(child.tag) == "plate"]
    # Geometry was translated to bed-local coordinates. Keep just one local
    # plate, even for a new workspace plate not present in the source 3MF.
    target_node = None
    for index, plate in enumerate(plates, start=1):
        if _xml_metadata(plate).get("plater_id", str(index)) == str(target_index):
            target_node = plate
        root.remove(plate)
    if target_node is None:
        target_node = ET.Element("plate")
    _set_xml_metadata(target_node, "plater_id", "1")
    assemble_node = _xml_child(root, "assemble")
    root.insert(list(root).index(assemble_node) if assemble_node is not None else len(root), target_node)
    target_manifest_plate = _target_plate(manifest, target_plate)
    _set_xml_metadata(target_node, "plater_name", str(target_manifest_plate.get("name") or ""))
    bed_type = str(target_manifest_plate.get("bed_type") or "").strip()
    if bed_type:
        _set_xml_metadata(target_node, "bed_type", bed_type)

    existing_instances: list[tuple[ET.Element, ET.Element, dict[str, str]]] = []
    for plate in plates:
        for child in list(plate):
            if _xml_local_name(child.tag) == "model_instance":
                existing_instances.append((plate, child, _xml_metadata(child)))
                plate.remove(child)
    used_instances: set[int] = set()
    for item in selected:
        object_id = str(item["object_id"])
        instance_id = str(item["source_instance_id"])
        chosen: Optional[ET.Element] = None
        for index, (_, candidate, metadata) in enumerate(existing_instances):
            if index in used_instances or metadata.get("object_id") != object_id:
                continue
            if instance_id and metadata.get("instance_id") != instance_id:
                continue
            used_instances.add(index)
            chosen = candidate
            break
        if chosen is None:
            chosen = ET.Element("model_instance")
            _set_xml_metadata(chosen, "object_id", object_id)
            _set_xml_metadata(chosen, "instance_id", instance_id or "0")
            identify_id = str(item["instance"].get("identify_id") or "")
            if identify_id:
                _set_xml_metadata(chosen, "identify_id", identify_id)
        target_node.append(chosen)

    assemble = _xml_child(root, "assemble")
    if assemble is None:
        assemble = ET.SubElement(root, "assemble")
    matched: set[str] = set()
    for child in list(assemble):
        if _xml_local_name(child.tag) != "assemble_item":
            continue
        record = next(
            (
                item
                for item in selected
                if str(child.attrib.get("object_id") or "") == str(item["object_id"])
                and (
                    not str(item["source_instance_id"])
                    or str(child.attrib.get("instance_id") or "") == str(item["source_instance_id"])
                )
            ),
            None,
        )
        if record is None:
            assemble.remove(child)
            continue
        child.set("transform", _matrix_text(_updated_3mf_matrix(child.attrib.get("transform"), record["instance"], record["delta"])))
        matched.add(str(record["id"]))
    for item in selected:
        if str(item["id"]) in matched:
            continue
        ET.SubElement(
            assemble,
            "assemble_item",
            {
                "object_id": str(item["object_id"]),
                "instance_id": str(item["source_instance_id"] or "0"),
                "transform": _matrix_text(item["matrix"]),
                "offset": "0 0 0",
            },
        )
    return ET.tostring(root, encoding="utf-8", xml_declaration=True)


def _object_vertices(archive, root, object_id, path="3D/3dmodel.model", parents=()):
    """Yield object-local vertices, including nested production-extension components."""
    key = (path, object_id)
    if key in parents or len(parents) >= 32:
        raise ValueError("3MF 组件引用循环或嵌套过深")
    obj = next((node for node in root.findall("./{*}resources/{*}object") if node.get("id") == object_id), None)
    if obj is None:
        raise ValueError(f"3MF 找不到对象 {object_id}")
    for vertex in obj.iterfind("./{*}mesh/{*}vertices/{*}vertex"):
        yield float(vertex.attrib["x"]), float(vertex.attrib["y"]), float(vertex.attrib["z"])
    for child in obj.iterfind("./{*}components/{*}component"):
        child_path = child.get(f"{{{THREE_MF_PRODUCTION_NS}}}path", path).lstrip("/")
        child_root = root if child_path == path else ET.fromstring(archive.read(child_path))
        matrix = _matrix_values(child.get("transform"))
        for point in _object_vertices(archive, child_root, child.get("objectid"), child_path, parents + (key,)):
            yield _apply_matrix(point, matrix)


def _apply_matrix(point, matrix):
    x, y, z = point
    return tuple(x * matrix[i] + y * matrix[3 + i] + z * matrix[6 + i] + matrix[9 + i] for i in range(3))


def _place_transformed_object(vertices, source, matrix, instance):
    # The preview rotates a bottom-centred wrapper, not the 3MF build origin.
    # A rotated bounding box can touch the bed while the mesh itself floats.
    low, high = [math.inf] * 3, [-math.inf] * 3
    bottom = math.inf
    for point in vertices:
        original = _apply_matrix(point, source)
        for i, value in enumerate(original):
            low[i] = min(low[i], value)
            high[i] = max(high[i], value)
        bottom = min(bottom, _apply_matrix(point, matrix)[2])
    if not math.isfinite(bottom):
        raise ValueError("3MF 对象缺少有效的网格顶点")
    pivot = [(low[0] + high[0]) / 2, (low[1] + high[1]) / 2, low[2]]
    offset = [source[9 + i] - pivot[i] for i in range(3)]
    rotated = _transform_point(tuple(offset), *_transform_lists(instance))
    matrix[9] += rotated[0]
    matrix[10] += rotated[1]
    matrix[11] -= bottom


def _rewrite_3mf_project(
    source: Path,
    target: Path,
    manifest: dict[str, Any],
    target_plate: str,
    records: list[dict[str, Any]],
) -> dict[str, Any]:
    with zipfile.ZipFile(source, "r") as archive:
        names = set(archive.namelist())
        if "3D/3dmodel.model" not in names:
            raise ValueError(f"3MF 缺少根模型: {source.name}")
        root = ET.fromstring(archive.read("3D/3dmodel.model"))
        build = _xml_child(root, "build")
        if build is None:
            raise ValueError(f"3MF 缺少 build 节点: {source.name}")
        build_items = [child for child in list(build) if _xml_local_name(child.tag) == "item"]
        selected: list[dict[str, Any]] = []
        selected_indices: set[int] = set()
        for record in records:
            instance = record["instance"]
            raw_index = instance.get("source_build_index")
            try:
                build_index = int(raw_index)
            except (TypeError, ValueError):
                build_index = 0 if len(build_items) == 1 else -1
            if build_index < 0 or build_index >= len(build_items):
                raise ValueError(f"无法定位 3MF 实例 {record['id']} 的 build item")
            if build_index in selected_indices:
                raise ValueError(f"3MF build item {build_index} 被多个草稿实例重复引用")
            selected_indices.add(build_index)
            build_item = build_items[build_index]
            delta = _instance_position_delta(manifest, instance, build_item.attrib.get("transform"))
            matrix = _updated_3mf_matrix(build_item.attrib.get("transform"), instance, delta)
            object_id = str(build_item.get("objectid") or build_item.get("object_id") or "")
            if _needs_mesh_transform(instance):
                source_matrix = _matrix_values(build_item.get("transform"))
                _place_transformed_object(_object_vertices(archive, root, object_id), source_matrix, matrix, instance)
                delta = [matrix[9 + i] - source_matrix[9 + i] for i in range(3)]
            build_item.set("transform", _matrix_text(matrix))
            selected.append(
                {
                    "id": str(record["id"]),
                    "instance": instance,
                    "build_index": build_index,
                    "object_id": object_id,
                    "source_instance_id": str(instance.get("source_instance_id") or ""),
                    "delta": delta,
                    "matrix": matrix,
                }
            )
        for index, build_item in enumerate(build_items):
            if index not in selected_indices:
                build.remove(build_item)

        replacements = {
            "3D/3dmodel.model": ET.tostring(root, encoding="utf-8", xml_declaration=True),
            "Metadata/model_settings.config": _prepare_3mf_model_settings(
                archive.read("Metadata/model_settings.config") if "Metadata/model_settings.config" in names else None,
                manifest,
                target_plate,
                selected,
            ),
        }
        target.parent.mkdir(parents=True, exist_ok=True)
        with zipfile.ZipFile(target, "w") as output:
            for info in archive.infolist():
                output.writestr(info, replacements.pop(info.filename, archive.read(info.filename)))
            for name, data in replacements.items():
                output.writestr(name, data, compress_type=zipfile.ZIP_DEFLATED)
    return {
        "source": str(source),
        "path": str(target),
        "target_plate": target_plate,
        "instances": [
            {
                "instance_id": item["id"],
                "source_build_index": item["build_index"],
                "position_delta": item["delta"],
                "matrix": item["matrix"],
            }
            for item in selected
        ],
    }


def _prepare_3mf_projects(
    job_dir: Path,
    manifest: dict[str, Any],
    target_plate: str,
    records: list[dict[str, Any]],
) -> list[dict[str, Any]]:
    grouped: dict[Path, list[dict[str, Any]]] = {}
    for record in records:
        path = record["path"] if isinstance(record["path"], Path) else Path(str(record["path"]))
        if path.suffix.lower() == ".3mf":
            grouped.setdefault(path, []).append(record)
    reports: dict[Path, dict[str, Any]] = {}
    for source, source_records in grouped.items():
        safe_name = re.sub(r"[^A-Za-z0-9_.-]+", "_", source.stem).strip("._") or "project"
        digest = hashlib.sha256(str(source).encode("utf-8")).hexdigest()[:10]
        target = job_dir / "transformed" / f"{safe_name}_{digest}_{target_plate}.3mf"
        reports[source] = _rewrite_3mf_project(source, target, manifest, target_plate, source_records)
    prepared: list[dict[str, Any]] = []
    for record in records:
        path = record["path"] if isinstance(record["path"], Path) else Path(str(record["path"]))
        report = reports.get(path)
        if report is None:
            prepared.append(record)
            continue
        next_record = dict(record)
        next_record["original_path"] = path
        next_record["path"] = Path(str(report["path"]))
        next_record["project_transform"] = next(
            item for item in report["instances"] if item["instance_id"] == str(record["id"])
        )
        prepared.append(next_record)
    return prepared


def _prepare_records(job_dir: Path, manifest: dict[str, Any], target_plate: str) -> list[dict[str, Any]]:
    records = _prepare_record_meshes(job_dir, _selected_instance_records(manifest, target_plate))
    return _prepare_3mf_projects(job_dir, manifest, target_plate, records)


def _record_paths(records: list[dict[str, Any]], *, original: bool = False) -> list[Path]:
    result: list[Path] = []
    seen: set[str] = set()
    for record in records:
        path = record.get("original_path") if original and record.get("original_path") else record["path"]
        if not isinstance(path, Path):
            path = Path(str(path))
        key = str(path)
        if key not in seen:
            seen.add(key)
            result.append(path)
    return result


def _filament_id(instance: dict[str, Any]) -> int:
    try:
        value = int(instance.get("filament_index", 0))
    except (TypeError, ValueError):
        value = 0
    return max(1, value + 1)


def _target_plate(manifest: dict[str, Any], target_plate: str) -> dict[str, Any]:
    target_plate_id = str(target_plate or "plate_1")
    for plate in manifest.get("plates") if isinstance(manifest.get("plates"), list) else []:
        if isinstance(plate, dict) and str(plate.get("id") or "") == target_plate_id:
            return plate
    return {"id": target_plate_id, "name": target_plate_id, "bed_type": ""}


def _can_use_assemble_list(records: list[dict[str, Any]]) -> bool:
    for record in records:
        path = record["path"]
        if not isinstance(path, Path) or path.suffix.lower() not in {".stl", ".obj"}:
            return False
    return bool(records)


def _bambu_bed_type(value: Any) -> str:
    raw = str(value or "").strip()
    key = re.sub(r"[^a-z0-9]+", "_", raw.lower()).strip("_")
    return {
        "supertack_plate": "Supertack Plate",
        "super_tack_plate": "Supertack Plate",
        "textured_plate": "Textured PEI Plate",
        "textured_pei_plate": "Textured PEI Plate",
        "cool_plate": "Cool Plate",
        "textured_cool_plate": "Textured Cool Plate",
        "hot_plate": "High Temp Plate",
        "high_temp_plate": "High Temp Plate",
        "eng_plate": "Engineering Plate",
        "engineering_plate": "Engineering Plate",
        "default_plate": "Default Plate",
    }.get(key, raw)


def _write_assemble_list(path: Path, manifest: dict[str, Any], target_plate: str, records: list[dict[str, Any]]) -> dict[str, Any]:
    plate = _target_plate(manifest, target_plate)
    options = _slice_options(manifest)
    plate_params = {}
    bed_type = str(plate.get("bed_type") or options.get("bed_type") or "").strip()
    if bed_type:
        plate_params["curr_bed_type"] = _bambu_bed_type(bed_type)
    build_volume = manifest.get("build_volume") if isinstance(manifest.get("build_volume"), dict) else {}
    center = _number_list(
        build_volume.get("center") if isinstance(build_volume, dict) else None,
        [float(plate.get("width") or 256) / 2, float(plate.get("depth") or 256) / 2],
    )
    objects: list[dict[str, Any]] = []
    for record in records:
        instance = record["instance"]
        transform = instance.get("transform") if isinstance(instance.get("transform"), dict) else {}
        position = _number_list(transform.get("position") if isinstance(transform, dict) else None, [0.0, 0.0, 0.0])
        objects.append(
            {
                "path": str(record["path"]),
                "count": 1,
                "filaments": [_filament_id(instance)],
                # Workspace positions are relative to the plate centre, while
                # the assemble-list geometry is measured from its lower-left
                # origin. Orca/Bambu adds only the multi-plate origin later.
                "pos_x": [center[0] + position[0]],
                "pos_y": [center[1] + position[1]],
                "pos_z": [position[2]],
                "assemble_index": [0],
                "print_params": {},
                "instance_id": record["id"],
            }
        )
    payload = {
        "plates": [
            {
                "plate_name": str(plate.get("name") or target_plate or "plate_1"),
                "need_arrange": bool(options.get("auto_arrange")),
                "plate_params": plate_params,
                "objects": objects,
            }
        ]
    }
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(payload, ensure_ascii=False, indent=2), encoding="utf-8")
    return payload


def _slice_options(manifest: dict[str, Any]) -> dict[str, Any]:
    params = manifest.get("slice_params") if isinstance(manifest.get("slice_params"), dict) else {}
    return {
        "layer_height": str(params.get("layer_height") or "0.20"),
        "bed_type": str(params.get("bed_type") or ""),
        "infill_sparse_density": str(params.get("infill_sparse_density") or "").strip(),
        "brim_type": str(params.get("brim_type") or "auto"),
        "print_sequence": str(params.get("print_sequence") or "by_layer"),
        "support_enable": bool(params.get("support_enable")),
        "support_type": str(params.get("support_type") or "tree(auto)"),
        "auto_arrange": bool(params.get("auto_arrange")),
        "auto_orient": bool(params.get("auto_orient")),
    }


def _slice_setting_args(options: dict[str, Any]) -> list[str]:
    brim_type = str(options.get("brim_type") or "auto").strip().lower()
    brim_type = {"auto": "auto_brim"}.get(brim_type, brim_type)
    print_sequence = str(options.get("print_sequence") or "by_layer").strip().lower()
    print_sequence = {"by_layer": "by layer", "by_object": "by object"}.get(print_sequence, print_sequence)
    pairs: dict[str, Any] = {
        "brim_type": brim_type,
        "print_sequence": print_sequence,
        "enable_support": "1" if bool(options.get("support_enable")) else "0",
    }
    if bool(options.get("support_enable")):
        pairs["support_type"] = str(options.get("support_type") or "tree(auto)").strip().lower()
    if str(options.get("bed_type") or "").strip():
        pairs["curr_bed_type"] = _bambu_bed_type(options.get("bed_type"))
    if str(options.get("infill_sparse_density") or "").strip():
        pairs["infill_sparse_density"] = str(options.get("infill_sparse_density") or "").strip()
        pairs["sparse_infill_density"] = str(options.get("infill_sparse_density") or "").strip()
    result: list[str] = []
    for key, value in pairs.items():
        result.extend(["--slice-setting", f"{key}={value}"])
    return result


def _manifest_presets(manifest: dict[str, Any]) -> dict[str, Any]:
    presets = manifest.get("presets") if isinstance(manifest.get("presets"), dict) else {}
    filaments = presets.get("filaments")
    if not isinstance(filaments, list):
        filaments = []
    return {
        "printer": str(presets.get("printer") or "").strip(),
        "process": str(presets.get("process") or "").strip(),
        "filaments": [str(item).strip() for item in filaments if str(item or "").strip()],
    }


def _write_dry_run_package(path: Path, manifest: dict[str, Any], plate_index: int, selected_instance_ids: list[str]) -> None:
    gcode_name = f"Metadata/plate_{plate_index}.gcode"
    options = _slice_options(manifest)
    gcode = "\n".join(
        [
            "; generated by bambu-deck slicer dry-run",
            f"; project = {manifest.get('name') or 'draft'}",
            f"; selected_instances = {len(selected_instance_ids)}",
            f"; auto_arrange = {int(options['auto_arrange'])}",
            f"; auto_orient = {int(options['auto_orient'])}",
            "; filament_type = PLA",
            "; nozzle_diameter = 0.4",
            "M73 P100 R0",
            "",
        ]
    ).encode("utf-8")
    plate_json = {
        "bed_type": options["bed_type"] or "textured_plate",
        "filament_ids": [0],
        "filament_colors": ["#FFFFFF"],
        "nozzle_diameter": 0.4,
        "version": 2,
    }
    project_settings = {
        "printer_model": "P1S",
        "printer_settings_id": manifest.get("presets", {}).get("printer") or "",
        "filament_type": ["PLA"],
        "filament_colour": ["#FFFFFF"],
        "layer_height": options["layer_height"],
        "initial_layer_print_height": options["layer_height"],
        "curr_bed_type": options["bed_type"],
        "infill_sparse_density": options["infill_sparse_density"],
        "sparse_infill_density": options["infill_sparse_density"],
        "brim_type": "auto_brim" if options["brim_type"] == "auto" else options["brim_type"],
        "print_sequence": {"by_layer": "by layer", "by_object": "by object"}.get(options["print_sequence"], options["print_sequence"]),
        "enable_support": "1" if options["support_enable"] else "0",
        "support_type": options["support_type"],
    }
    path.parent.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as archive:
        archive.writestr(gcode_name, gcode)
        archive.writestr(f"{gcode_name}.md5", hashlib.md5(gcode).hexdigest())
        archive.writestr(f"Metadata/plate_{plate_index}.json", json.dumps(plate_json, ensure_ascii=False))
        archive.writestr("Metadata/project_settings.config", json.dumps(project_settings, ensure_ascii=False))
        archive.writestr("Metadata/model_settings.config", "{}")
        archive.writestr("Metadata/slice_info.config", "{}")


def _run_real_slice(args: argparse.Namespace, manifest: dict[str, Any], plate_index: int, output_path: Path) -> dict[str, Any]:
    _validate_manifest_for_plate(manifest, args.target_plate)
    records = _prepare_records(args.job_dir, manifest, args.target_plate)
    selected_instance_ids = [str(record["id"]) for record in records]
    sources = _record_paths(records)
    original_sources = _record_paths(records, original=True)
    command = [
        sys.executable,
        str(Path(__file__).resolve().parent / "bambu_studio_slice.py"),
        "--output-dir",
        str(args.job_dir / "slice"),
        # Both the rewritten 3MF and the mesh assemble-list contain one bed.
        "--slice", "1",
        "--package-plate", str(plate_index),
        "--package-gcode-3mf",
        str(output_path),
    ]
    if args.bambu_studio_bin:
        command.extend(["--bambu-studio-bin", args.bambu_studio_bin])
    if getattr(args, "timeout", 0):
        command.extend(["--timeout", str(max(1, int(args.timeout)))])
    options = _slice_options(manifest)
    presets = _manifest_presets(manifest)
    if presets["printer"]:
        command.extend(["--machine-preset", str(presets["printer"])])
    if presets["process"]:
        command.extend(["--process-preset", str(presets["process"])])
    for filament_preset in presets["filaments"]:
        command.extend(["--filament-preset", filament_preset])
    if options["layer_height"]:
        command.extend(["--layer-height", str(options["layer_height"])])
    command.extend(_slice_setting_args(options))
    if options["auto_arrange"]:
        command.extend(["--arrange", "1"])
    if options["auto_orient"]:
        command.extend(["--orient", "1"])
    thumbnail_png = getattr(args, "thumbnail_png", None)
    if thumbnail_png and Path(thumbnail_png).is_file():
        command.extend(["--thumbnail-png", str(thumbnail_png)])
    assemble_list_path = ""
    if _can_use_assemble_list(records):
        assemble_list = _write_assemble_list(args.job_dir / "assemble_list.json", manifest, args.target_plate, records)
        assemble_list_path = str(args.job_dir / "assemble_list.json")
        command.extend(["--assemble-list", assemble_list_path])
    else:
        assemble_list = None
        for source in sources:
            command.extend(["--input", str(source)])
    completed = subprocess.run(command, text=True, capture_output=True, check=False)
    payload: dict[str, Any]
    try:
        payload = json.loads(completed.stdout or "{}")
    except Exception:
        payload = {"ok": False, "stdout": completed.stdout}
    payload.update({"worker_command": command, "returncode": completed.returncode})
    if completed.stderr:
        payload["stderr"] = completed.stderr
    if completed.returncode != 0:
        payload["ok"] = False
        if not payload.get("error"):
            try:
                detail = json.loads(completed.stderr or "{}")
            except ValueError:
                detail = None
            if isinstance(detail, dict) and detail.get("error"):
                payload["error"] = str(detail["error"])
    payload["slice_options"] = options
    payload["presets"] = presets
    payload["selected_instances"] = selected_instance_ids
    payload["selected_sources"] = [str(source) for source in original_sources]
    if assemble_list_path:
        payload["assemble_list_path"] = assemble_list_path
        payload["assemble_list"] = assemble_list
    transformed = [
        {
            "instance_id": str(record["id"]),
            "source": str(record.get("original_path") or record["path"]),
            "path": str(record["path"]),
            "transform": record.get("mesh_transform"),
        }
        for record in records
        if record.get("mesh_transform")
    ]
    if transformed:
        payload["transformed_meshes"] = transformed
    transformed_3mf = [
        {
            "instance_id": str(record["id"]),
            "source": str(record.get("original_path") or record["path"]),
            "path": str(record["path"]),
            "transform": record.get("project_transform"),
        }
        for record in records
        if record.get("project_transform")
    ]
    if transformed_3mf:
        payload["transformed_3mf"] = transformed_3mf
    return payload


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description="Run bambu-deck slicer jobs from a draft manifest.")
    parser.add_argument("--manifest", required=True, type=Path)
    parser.add_argument("--job-dir", required=True, type=Path)
    parser.add_argument("--target-plate", default="plate_1")
    parser.add_argument("--thumbnail-png", type=Path)
    parser.add_argument("--bambu-studio-bin", default="")
    parser.add_argument("--timeout", type=int, default=0, help="真实切片超时时间，单位秒；0 表示不限制。")
    parser.add_argument("--dry-run", action="store_true")
    args = parser.parse_args(argv)
    try:
        manifest = _read_manifest(args.manifest)
        args.job_dir.mkdir(parents=True, exist_ok=True)
        plate_index = _target_plate_index(args.target_plate)
        _validate_manifest_for_plate(manifest, args.target_plate)
        output_path = args.job_dir / f"{Path(str(manifest.get('name') or 'sliced')).stem}_plate_{plate_index}.gcode.3mf"
        if args.dry_run:
            records = _prepare_records(args.job_dir, manifest, args.target_plate)
            selected_instance_ids = [str(record["id"]) for record in records]
            original_sources = _record_paths(records, original=True)
            assemble_list_path = ""
            assemble_list = None
            if _can_use_assemble_list(records):
                assemble_list_path = str(args.job_dir / "assemble_list.json")
                assemble_list = _write_assemble_list(Path(assemble_list_path), manifest, args.target_plate, records)
            diagnostic_path = args.job_dir / f"validation_plate_{plate_index}.diagnostic.gcode.3mf"
            _write_dry_run_package(diagnostic_path, manifest, plate_index, selected_instance_ids)
            result = {
                "ok": True,
                "mode": "dry_run",
                "validation_only": True,
                "printable": False,
                "message": "切片参数校验完成；未调用 Bambu Studio，不生成可打印文件",
                "output_path": "",
                "diagnostic_output_path": str(diagnostic_path),
                "target_plate_index": plate_index,
                "slice_options": _slice_options(manifest),
                "presets": _manifest_presets(manifest),
                "selected_instances": selected_instance_ids,
                "selected_sources": [str(source) for source in original_sources],
                "assemble_list_path": assemble_list_path,
                "assemble_list": assemble_list,
            }
            transformed = [
                {
                    "instance_id": str(record["id"]),
                    "source": str(record.get("original_path") or record["path"]),
                    "path": str(record["path"]),
                    "transform": record.get("mesh_transform"),
                }
                for record in records
                if record.get("mesh_transform")
            ]
            if transformed:
                result["transformed_meshes"] = transformed
            transformed_3mf = [
                {
                    "instance_id": str(record["id"]),
                    "source": str(record.get("original_path") or record["path"]),
                    "path": str(record["path"]),
                    "transform": record.get("project_transform"),
                }
                for record in records
                if record.get("project_transform")
            ]
            if transformed_3mf:
                result["transformed_3mf"] = transformed_3mf
        else:
            result = _run_real_slice(args, manifest, plate_index, output_path)
            result["output_path"] = str(output_path) if output_path.exists() else str(result.get("output_path") or "")
            result["target_plate_index"] = plate_index
        print(json.dumps(result, ensure_ascii=False, indent=2))
        return 0 if result.get("ok") else 2
    except Exception as exc:
        print(json.dumps({"ok": False, "error": str(exc), "error_type": exc.__class__.__name__}, ensure_ascii=False, indent=2))
        return 2


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
