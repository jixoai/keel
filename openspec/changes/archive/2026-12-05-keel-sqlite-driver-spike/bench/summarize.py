#!/usr/bin/env python3
"""Summarize benchmark JSON files into a markdown table.

Reads only <results>/<driver>-<shape>-r<N>.json names written by run.sh, so a
stale probe or ad-hoc run cannot enter the medians.
"""
import json
import re
import statistics
import sys
from pathlib import Path

BENCH_NAME = re.compile(r"^(modernc|liustack)-(prod2|prod2k|tx1|tx10|auto|busy0)(-|\.)")

SHAPES = [
    ("prod2", "tx batch=1, 2 conns, 500/worker"),
    ("prod2k", "tx batch=1, 2 conns, 2000/worker"),
    ("tx1", "tx batch=1, 64 conns (stress)"),
    ("tx10", "tx batch=10, 64 conns (stress)"),
    ("auto", "autocommit, 64 conns (stress)"),
]


def shape_of(path: Path) -> str:
    m = BENCH_NAME.match(path.name)
    return m.group(2) if m else ""


def main(results_dir: Path) -> None:
    rows = {}
    probes = {}
    for path in sorted(results_dir.glob("*.json")):
        if not BENCH_NAME.match(path.name):
            continue
        data = json.loads(path.read_text())
        if "mode" not in data or "latency" not in data:
            continue
        driver = "modernc" if data["driver"].startswith("modernc") else "liustack"
        key = shape_of(path)
        if key == "busy0":
            probes[driver] = data
            continue
        rows.setdefault((key, driver), []).append(data)

    print("| shape | driver | runs | inserts/s median (min-max) | tx/s median | p50 us/op | p95 us/op | p99 us/op | peak RSS MiB | failures (3-run sum) | busy (3-run sum) |")
    print("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
    for key, label in SHAPES:
        for driver in ["modernc", "liustack"]:
            runs = rows.get((key, driver), [])
            if not runs:
                continue
            tps = [r["throughput_inserts_per_sec"] for r in runs]
            txps = [r["throughput_transactions_per_sec"] for r in runs]
            peak = [r["memory"]["rss_peak_bytes"] / (1024 * 1024) for r in runs]
            failures = sum(r["failures"] for r in runs)
            busy = sum(r["busy_errors"] for r in runs)
            med = lambda xs: statistics.median(xs)
            print(
                f"| {label} | {driver} | {len(runs)} | "
                f"{med(tps):,.0f} ({min(tps):,.0f}-{max(tps):,.0f}) | "
                f"{med(txps):,.0f} | {med([r['latency']['p50_us'] for r in runs]):,.0f} | "
                f"{med([r['latency']['p95_us'] for r in runs]):,.0f} | "
                f"{med([r['latency']['p99_us'] for r in runs]):,.0f} | "
                f"{med(peak):,.0f} | {failures} | {busy} |"
            )

    print()
    print("Notes: p50/p95/p99 are per operation. For `tx batch=10` one operation is")
    print("a 10-row transaction, so its latency is not comparable to a single")
    print("insert. failures/busy are sums over the three runs, not per-run rates.")
    print("The 2-conn shapes match the store's tenant pool clamp")
    print("(`internal/store/sqlite_tenant_pool.go`); the 64-conn shapes are")
    print("contention stress only.")
    print()
    print("busy_timeout=0 probe (one run per driver, tx batch=1, 64 conns):")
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
