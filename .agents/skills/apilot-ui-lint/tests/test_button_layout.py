import json
from pathlib import Path
import runpy
import tempfile
import unittest


score = runpy.run_path(str(Path(__file__).resolve().parents[1] /
                           "scripts/score-button-layout.py"))["score"]
CASE = "zh-Hans-680x580-tasks.json"
PAGE = "任务列表"


class ButtonLayoutTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.folder = Path(temp.name)
        self.rows = [
            dict(Kind="action", Group="edit", Label="取消", X=8, W=100, H=30, Want=54),
            dict(Kind="action", Group="edit", Label="保存修改", X=116, W=100, H=30, Want=100),
            dict(Kind="icon", Label="选项", X=224, W=32, H=30, Want=16),
        ]

    def page(self, before=None):
        (self.folder / CASE).write_text(json.dumps(self.rows))
        result = score(self.folder, before)
        self.assertIsNone(result["total"])
        return result["pages"][PAGE]

    def test_group_is_local_to_one_scene_and_preserves_measurements(self):
        page = self.page()
        self.assertEqual(page["passed"], 1)
        self.assertIsNone(page["score"])
        group = page["groups"][CASE]["edit"]
        self.assertEqual(group["target"], 100)
        self.assertEqual([r["Want"] for r in group["members"]], [54, 100])
        self.assertEqual(page["controls"]["icon"], 1)
        self.rows[1].update(W=101, Clipped=None)
        self.assertEqual(self.page()["passed"], 1)
        self.rows[1].update(W=102, Clipped=True)
        page = self.page()
        self.assertEqual(page["passed"], 0)
        self.assertEqual([r["reasons"] for r in page["failed"][CASE]],
                         [["unequal"], ["clipped", "unequal"]])

    def test_uniform_width_still_checks_intrinsic_size_bounds_and_clipping(self):
        for width, reason in [(96, "compression"), (104, "stretch")]:
            for row in self.rows[:2]:
                row["W"] = width
            self.assertEqual([r["reasons"] for r in self.page()["failed"][CASE]],
                             [[reason], [reason]])
        self.rows[0].update(W=64, Clipped=True)
        self.rows[1].update(W=64, Want=48, X=620)
        self.assertEqual([r["reasons"] for r in self.page()["failed"][CASE]],
                         [["clipped"], ["outside"]])

    def test_legacy_widths_and_baseline_identity(self):
        before = self.folder / "before"
        before.mkdir()
        (before / CASE).write_text(json.dumps(self.rows[::-1]))
        self.assertEqual(self.page(before)["passed"], 1)
        for row in self.rows[:2]:
            del row["Group"]
        with self.assertRaisesRegex(ValueError, "changed controls or groups"):
            self.page(before)
        page = self.page()
        self.assertNotIn("groups", page)
        self.assertEqual(page["failed"][CASE][0]["reasons"], ["stretch"])

    def test_invalid_group_inputs(self):
        for index, key, value in [(2, "Group", "edit"), (1, "Group", " "),
                                  (1, "Group", None), (0, "Want", True),
                                  (0, "W", float("nan")), (0, "Clipped", 1)]:
            with self.subTest(key=key, value=value):
                previous = self.rows[index].copy()
                self.rows[index][key] = value
                with self.assertRaises(ValueError):
                    self.page()
                self.rows[index] = previous

    def test_clipping_coverage_excludes_icons_and_unknown_values(self):
        self.assertEqual(self.page()["clipping"], dict(measured=0, unmeasured=2, clipped=0))
        self.rows[0]["Clipped"] = False
        self.rows[1]["Clipped"] = None
        self.assertEqual(self.page()["clipping"], dict(measured=1, unmeasured=1, clipped=0))
        self.rows[1]["Clipped"] = True
        self.assertEqual(self.page()["clipping"], dict(measured=2, unmeasured=0, clipped=1))
