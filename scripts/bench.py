#!/usr/bin/env python3
"""Time foldgrep, grep and ripgrep on a folder.

Usage: bench.py <foldgrep binary> <folder> [runs]

Each command runs once to warm the file cache and then <runs> times (default
7). The table shows the median wall time and the number of lines found.
"""
import os
import shutil
import statistics
import subprocess
import sys
import time

tool, folder = os.path.abspath(sys.argv[1]), sys.argv[2]
runs = int(sys.argv[3]) if len(sys.argv) > 3 else 7
env = dict(os.environ, LC_ALL="C.UTF-8")

commands = []
for pattern in ["brûlée", "café", "검색"]:
    commands.append(("grep -rF", ["grep", "-rF", "--", pattern, "."], pattern))
    if shutil.which("rg"):
        commands.append(("rg -F", ["rg", "-F", "--", pattern, "."], pattern))
    for flags in ["--exact", "", "-i", "--compat", "--no-accent"]:
        commands.append((f"foldgrep {flags}".strip(), [tool, *flags.split(), "--", pattern, "."], pattern))

print("| Pattern | Command | Median time | Lines found |")
print("| --- | --- | ---: | ---: |")
for name, args, pattern in commands:
    times = []
    for i in range(runs + 1):
        start = time.perf_counter()
        out = subprocess.run(args, cwd=folder, env=env, capture_output=True).stdout
        if i:
            times.append(time.perf_counter() - start)
    lines = out.count(b"\n")
    print(f"| `{pattern}` | `{name}` | {statistics.median(times) * 1000:.0f} ms | {lines} |")
