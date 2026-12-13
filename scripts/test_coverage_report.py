"""Tests for coverage_report.py: merging, the floor, the badge and bad input."""
from __future__ import annotations

import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("coverage_report.py")
PREFIX = "github.com/thecodingrasta/testdesk/"

# Two test binaries report the same blocks; a block counts as covered when any run hit it.
PROFILE = f"""mode: atomic
{PREFIX}internal/a/a.go:1.1,2.2 4 0
{PREFIX}internal/a/a.go:1.1,2.2 4 3
{PREFIX}internal/a/a.go:3.1,4.2 6 0
{PREFIX}internal/b/b.go:1.1,2.2 10 1
"""


def run(profile: str, *extra: str, name: str = "cover.out") -> subprocess.CompletedProcess[str]:
    with tempfile.TemporaryDirectory() as directory:
        path = Path(directory) / name
        path.write_text(profile, encoding="utf-8")
        return subprocess.run([sys.executable, str(SCRIPT), str(path), *extra], capture_output=True, text=True, check=False)


class CoverageReportTests(unittest.TestCase):
    def test_a_block_hit_by_any_run_is_covered_and_the_total_counts_statements(self) -> None:
        result = run(PROFILE, "--top", "5")
        self.assertEqual(result.returncode, 0, result.stderr)
        # 14 of 20 statements: a.go has 4 covered (second run) and 6 missed, b.go has 10 covered.
        self.assertIn("total coverage: 70.0% (14 of 20 statements)", result.stdout)
        self.assertIn("6 missed of    10 ( 40.0%)  internal/a/a.go", result.stdout)
        self.assertNotIn("internal/b/b.go", result.stdout, "a fully covered file is not listed")

    def test_the_floor_fails_below_and_passes_at_or_above(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            profile = Path(directory) / "cover.out"
            profile.write_text(PROFILE, encoding="utf-8")
            floor = Path(directory) / "floor.txt"
            outcomes = {}
            for value in ("70", "71"):
                floor.write_text(value + "\n", encoding="utf-8")
                outcomes[value] = subprocess.run([sys.executable, str(SCRIPT), str(profile), "--floor", str(floor)], capture_output=True, text=True, check=False)
            self.assertEqual(outcomes["70"].returncode, 0)
            self.assertIn("at or above the floor of 70%", outcomes["70"].stdout)
            self.assertEqual(outcomes["71"].returncode, 1)
            self.assertIn("below the floor of 71%", outcomes["71"].stderr)

    def test_the_badge_is_a_shields_endpoint_document_with_a_colour_per_band(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            profile = Path(directory) / "cover.out"
            badge = Path(directory) / "nested" / "coverage.json"
            for covered, colour in ((100, "brightgreen"), (85, "green"), (72, "yellowgreen"), (60, "yellow"), (50, "orange"), (10, "red")):
                body = f"mode: set\n{PREFIX}x/x.go:1.1,2.2 {covered} 1\n"
                if covered < 100:
                    body += f"{PREFIX}x/x.go:3.1,4.2 {100 - covered} 0\n"
                profile.write_text(body, encoding="utf-8")
                result = subprocess.run([sys.executable, str(SCRIPT), str(profile), "--badge", str(badge)], capture_output=True, text=True, check=False)
                self.assertEqual(result.returncode, 0, result.stderr)
                document = json.loads(badge.read_text(encoding="utf-8"))
                self.assertEqual(document, {"schemaVersion": 1, "label": "coverage", "message": f"{covered:.1f}%", "color": colour})

    def test_a_file_that_is_not_a_go_profile_or_has_a_damaged_line_is_refused(self) -> None:
        self.assertNotEqual(run("hello\n").returncode, 0)
        self.assertNotEqual(run("mode: set\nnot a block\n").returncode, 0)

    def test_an_empty_profile_is_fully_covered_rather_than_a_division_by_zero(self) -> None:
        result = run("mode: set\n")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("total coverage: 100.0% (0 of 0 statements)", result.stdout)


if __name__ == "__main__":
    unittest.main()
