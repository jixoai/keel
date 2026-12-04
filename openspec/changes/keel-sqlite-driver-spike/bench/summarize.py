#!/usr/bin/env python3
"""Summarize benchmark JSON files into a markdown table.

Reads <results>/<driver>-<label>-r<N>.json and prints median/min/max for the
three measured shapes plus the busy_timeout=0 probe.
"""
import json
import statistics
import sys
from pathlib import Path


def main(results_dir: Path) -> None:
    rows = {}
    probes = {}
    for path in sorted(results_dir.glob("*.json")):
        data = json.loads(path.read_text())
        if "mode" not in data or "latency" not in data:
            continue
        driver = "modernc" if data["driver"].startswith("modernc") else "liustack"
        if "-busy0" in path.name:
            probes[driver] = data
            continue
        mode = data["mode"]
        batch = data["batch"]
        if mode == "tx" and batch == 1:
            shape = "tx batch=1"
        elif mode == "tx":
            shape = f"tx batch={batch}"
        else:
            shape = "autocommit"
        rows.setdefault((shape, driver), []).append(data)

    print("| shape | driver | runs | inserts/s median (min-max) | tx/s median | p50 us | p95 us | p99 us | peak RSS MiB | failures | busy |")
    print("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
    for shape in ["tx batch=1", "tx batch=10", "autocommit"]:
        for driver in ["modernc", "liustack"]:
            runs = rows.get((shape, driver), [])
            if not runs:
                continue
            tps = [r["throughput_inserts_per_sec"] for r in runs]
            txps = [r["throughput_transactions_per_sec"] for r in runs]
            peak = [r["memory"]["rss_peak_bytes"] / (1024 * 1024) for r in runs]
            failures = sum(r["failures"] for r in runs)
            busy = sum(r["busy_errors"] for r in runs)
            med = lambda xs: statistics.median(xs)
            print(
                f"| {shape} | {driver} | {len(runs)} | "
                f"{med(tps):,.0f} ({min(tps):,.0f}-{max(tps):,.0f}) | "
                f"{med(txps):,.0f} | {med([r['latency']['p50_us'] for r in runs]):,.0f} | "
                f"{med([r['latency']['p95_us'] for r in runs]):,.0f} | "
                f"{med([r['latency']['p99_us'] for r in runs]):,.0f} | "
                f"{med(peak):,.0f} | {failures} | {busy} |"
            )

    print()
    print("busy_timeout=0 probe (one run per driver, tx batch=1):")
    print()
    print("| driver | inserts/s | successes | failures | SQLITE_BUSY | SQLITE_LOCKED |")
    print("|---|---:|---:|---:|---:|---:|")
    for driver in ["modernc", "liustack"]:
        r = probes.get(driver)
        if r:
            print(
                f"| {driver} | {r['throughput_inserts_per_sec']:,.0f} | {r['successes']:,} | "
                f"{r['failures']:,} | {r['busy_errors']:,} | {r['locked_errors']:,} |"
            )
        else:
            print(f"| {driver} | n/a | n/a | n/a | n/a | n/a |")


if __name__ == "__main__":
    main(Path(sys.argv[1] if len(sys.argv) > 1 else "results"))
