#!/usr/bin/env python3
"""Summarise a Go coverage profile and enforce the repository's coverage floor.

The Go profile is the source of truth for the coverage badge. This script reads the
raw profile rather than `go tool cover -func` so that the number counts statements,
the same way `go test -cover` does, and so that the per-file ranking can point at
what is still untested.

Usage:
  coverage_report.py PROFILE [--floor FILE] [--badge FILE] [--top N]

  --floor FILE   fail (exit 1) when total coverage is below the integer in FILE
  --badge FILE   write a shields.io endpoint JSON (schemaVersion 1) to FILE
  --top N        list the N files with the most uncovered statements
"""
from __future__ import annotations

import argparse
import json
import re
import sys
from pathlib import Path

BLOCK = re.compile(r"^(?P<file>.+?):\d+\.\d+,\d+\.\d+ (?P<statements>\d+) (?P<count>\d+)$")
MODULE_PREFIX = "github.com/thecodingrasta/testdesk/"


def read_profile(path: Path) -> dict[str, list[int]]:
    """Return {file: [statements, missed]}. A block counts as covered if any run hit it."""
    blocks: dict[tuple[str, str], tuple[int, bool]] = {}
    lines = path.read_text(encoding="utf-8").splitlines()
    if not lines or not lines[0].startswith("mode:"):
        raise SystemExit(f"{path} is not a Go coverage profile")
    for line in lines[1:]:
        match = BLOCK.match(line)
        if not match:
            raise SystemExit(f"unreadable coverage line: {line!r}")
        key = (match["file"], line.rsplit(" ", 2)[0])
        statements = int(match["statements"])
        covered = int(match["count"]) > 0
        previous = blocks.get(key)
        blocks[key] = (statements, covered or (previous[1] if previous else False))
    files: dict[str, list[int]] = {}
    for (file, _), (statements, covered) in blocks.items():
        entry = files.setdefault(file.removeprefix(MODULE_PREFIX), [0, 0])
        entry[0] += statements
        if not covered:
            entry[1] += statements
    return files


def percent(statements: int, missed: int) -> float:
    return 100.0 * (statements - missed) / statements if statements else 100.0


def badge_colour(value: float) -> str:
    for threshold, colour in ((90, "brightgreen"), (80, "green"), (70, "yellowgreen"), (60, "yellow"), (50, "orange")):
        if value >= threshold:
            return colour
    return "red"


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("profile", type=Path)
    parser.add_argument("--floor", type=Path)
    parser.add_argument("--badge", type=Path)
    parser.add_argument("--top", type=int, default=0)
    args = parser.parse_args()

    files = read_profile(args.profile)
    statements = sum(entry[0] for entry in files.values())
    missed = sum(entry[1] for entry in files.values())
    total = percent(statements, missed)
    print(f"total coverage: {total:.1f}% ({statements - missed} of {statements} statements)")

    for file, (count, miss) in sorted(files.items(), key=lambda item: -item[1][1])[: args.top]:
        if miss:
            print(f"  {miss:5d} missed of {count:5d} ({percent(count, miss):5.1f}%)  {file}")

    if args.badge:
        args.badge.parent.mkdir(parents=True, exist_ok=True)
        args.badge.write_text(
            json.dumps({"schemaVersion": 1, "label": "coverage", "message": f"{total:.1f}%", "color": badge_colour(total)}) + "\n",
            encoding="utf-8",
        )

    if args.floor:
        floor = int(args.floor.read_text(encoding="utf-8").strip())
        if total < floor:
            print(f"coverage {total:.1f}% is below the floor of {floor}% in {args.floor}", file=sys.stderr)
            return 1
        print(f"coverage is at or above the floor of {floor}%")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
