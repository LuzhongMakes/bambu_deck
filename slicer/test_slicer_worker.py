"""Single-bed export regressions. Run: python3 -m unittest discover -s slicer."""
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import xml.etree.ElementTree as ET
import zipfile

import bambu_studio_slice as cli
import slicer_worker as worker


class PlateExportTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.path = Path(temp.name)
        self.source = self.path / "project.3mf"
        with zipfile.ZipFile(self.source, "w") as z:
            z.writestr("3D/3dmodel.model", f'''<model xmlns:p="{worker.THREE_MF_PRODUCTION_NS}">
              <resources><object id="2"><components>
                <component p:path="/3D/part.model" objectid="3" transform="1 0 0 0 1 0 0 0 1 0 0 2"/>
              </components></object></resources>
              <build><item objectid="1"/><item objectid="2" transform="1 0 0 0 1 0 0 0 1 430 128 5"/></build>
            </model>''')
            z.writestr("3D/part.model", '''<model><resources><object id="3"><mesh><vertices>
              <vertex x="-1" y="-2" z="-3"/><vertex x="1" y="2" z="3"/>
            </vertices></mesh></object></resources></model>''')
            z.writestr("Metadata/model_settings.config", '''<config>
              <plate><metadata key="plater_id" value="1"/></plate>
              <plate><metadata key="plater_id" value="2"/><model_instance>
              <metadata key="object_id" value="2"/><metadata key="identify_id" value="42"/>
              </model_instance></plate></config>''')
        self.manifest = {
            "sources": [{"id": "src", "path": str(self.source)}],
            "plates": [{"id": "plate_2", "name": "Selected", "objects": ["a"]}],
            "instances": {"a": {"source_id": "src", "source_build_index": 1, "plate_id": "plate_2",
                                "transform": {"position": [-5, 2, 7], "rotation": [90, 0, 0]}}},
        }

    def test_rotation_and_production_component_on_local_bed(self):
        record, = worker._prepare_records(self.path, self.manifest, "plate_2")
        with zipfile.ZipFile(record["path"]) as z:
            root = ET.fromstring(z.read("3D/3dmodel.model"))
            item, = root.findall("build/item")
            self.assertEqual(item.get("objectid"), "2")
            matrix = worker._matrix_values(item.get("transform"))
            points = [worker._apply_matrix(v, matrix) for v in worker._object_vertices(z, root, "2")]
            self.assertEqual(points, [(122, 130, 0), (124, 124, 4)])
            plate, = ET.fromstring(z.read("Metadata/model_settings.config")).findall("plate")
            self.assertEqual(worker._xml_metadata(plate)["plater_id"], "1")
            self.assertEqual(worker._xml_metadata(plate)["plater_name"], "Selected")
            self.assertEqual(worker._xml_metadata(plate.find("model_instance"))["identify_id"], "42")

    def test_package_keeps_workspace_plate(self):
        (self.path / "plate_1.gcode").write_bytes(b"G1 X10\n")
        (self.path / "plate_2.gcode").write_bytes(b"not the sliced bed")
        args = cli.parse_args(["--slice", "1", "--package-plate", "2", "--output-dir", str(self.path),
                               "--package-gcode-3mf", "test.gcode.3mf"])
        args.original_inputs = []
        with patch.object(cli, "_bambu_config_root", return_value=self.path):
            package = cli._package_gcode_3mf(args)
        self.assertTrue(package["structure_ok"])
        with zipfile.ZipFile(package["path"]) as z:
            self.assertEqual(z.read("Metadata/plate_2.gcode"), b"G1 X10\n")
            self.assertNotIn("Metadata/plate_1.gcode", z.namelist())
            self.assertIn(b'key="index" value="2"', z.read("Metadata/slice_info.config"))
            self.assertIn(b'key="plater_id" value="2"', z.read("Metadata/model_settings.config"))

    def test_rotation_order_matches_preview(self):
        actual = worker._rotate_point((1, 0, 0), [90, 0, 90])
        self.assertAlmostEqual(actual[2], 1)

    def test_engine_errors_identify_logical_plate(self):
        result = self.path / "result.json"
        result.write_text(json.dumps({"return_code": -50}))
        self.assertIn("第 2 盘切片失败（Bambu Studio -50）", cli._slice_failure(self.path, "2", 206))
        result.write_text(json.dumps({"return_code": -100, "sliced_plates": [{"warning_message": "empty layer"}]}))
        self.assertIn("empty layer", cli._slice_failure(self.path, "2", 156))
        result.write_text("{")
        self.assertIn("156", cli._slice_failure(self.path, "2", 156))
