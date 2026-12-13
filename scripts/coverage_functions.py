#!/usr/bin/env python3
"""List the functions with the most uncovered statements in a Go coverage profile.

`go tool cover -func` skips files that are not part of the default build (build
tags, other platforms), which hides exactly the code a badge should count. This
reads the profile directly and attributes each block to the function that
contains it by parsing the source for `func` declarations.

Usage: coverage_functions.py PROFILE [--top N] [--path SUBSTRING]
"""
from __future__ import annotations

import argparse
import re
from pathlib import Path

BLOCK = re.compile(r"^(?P<file>.+?):(?P<start>\d+)\.\d+,(?P<end>\d+)\.\d+ (?P<statements>\d+) (?P<count>\d+)$")
FUNC = re.compile(r"^func\s+(?:\([^)]*\)\s*)?(?P<name>[A-Za-z_][A-Za-z0-9_]*)")
MODULE_PREFIX = "github.com/thecodingrasta/testdesk/"


def functions(path: Path) -> list[tuple[int, str]]:
    found = []
    for number, line in enumerate(path.read_text(encoding="utf-8", errors="replace").splitlines(), start=1):
        match = FUNC.match(line)
        if match:
            found.append((number, match["name"]))
    return found


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("profile", type=Path)
    parser.add_argument("--top", type=int, default=40)
    parser.add_argument("--path", default="")
    args = parser.parse_args()

    covered: dict[tuple[str, str], bool] = {}
    statements: dict[tuple[str, str], tuple[int, int]] = {}
    for line in args.profile.read_text(encoding="utf-8").splitlines()[1:]:
        match = BLOCK.match(line)
        if not match:
            continue
        key = (match["file"], f"{match['start']}-{match['end']}")
        statements[key] = (int(match["start"]), int(match["statements"]))
        covered[key] = covered.get(key, False) or int(match["count"]) > 0

    cache: dict[str, list[tuple[int, str]]] = {}
    totals: dict[tuple[str, str], list[int]] = {}
    for (file, span), (start, count) in statements.items():
        relative = file.removeprefix(MODULE_PREFIX)
        if args.path not in relative:
            continue
        if relative not in cache:
            cache[relative] = functions(Path(relative)) if Path(relative).exists() else []
        owner = "(top level)"
        for number, name in cache[relative]:
            if number <= start:
                owner = name
        entry = totals.setdefault((relative, owner), [0, 0])
        entry[0] += count
        if not covered[(file, span)]:
            entry[1] += count

    ranked = sorted(totals.items(), key=lambda item: -item[1][1])
    for (file, name), (count, missed) in ranked[: args.top]:
        if missed:
            print(f"{missed:4d} of {count:4d} missed  {file}: {name}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
