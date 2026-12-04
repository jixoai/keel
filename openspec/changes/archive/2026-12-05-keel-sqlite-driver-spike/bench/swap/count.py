#!/usr/bin/env python3
"""Count go test -json results per package.

Usage: count.py results/swap-adapter.json results/swap-store.json ...

Top-level tests are names without "/", subtests are names with "/". A package
result event (no Test field) is counted separately. This is the evidence behind
the pass/fail numbers in REPORT.md; run it instead of eyeballing test output.
"""
import collections
import json
import sys


def counts(path):
    per = collections.defaultdict(collections.Counter)
    for line in open(path):
        line = line.strip()
        if not line.startswith("{"):
            continue
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        action = event.get("Action")
        test = event.get("Test")
        pkg = event.get("Package", "")
        if action not in ("pass", "fail", "skip"):
            continue
        if test:
            kind = "top" if "/" not in test else "sub"
            per[pkg][f"{kind}_{action}"] += 1
        else:
            per[pkg][f"pkg_{action}"] += 1
    return per


def main(paths):
    print("| package | top pass | top fail | top skip | sub pass | sub fail | sub skip | package |")
    print("|---|---:|---:|---:|---:|---:|---:|---|")
    totals = collections.Counter()
    for path in paths:
        per = counts(path)
        for pkg, c in sorted(per.items()):
            totals.update(c)
            package = "pass" if c["pkg_pass"] else ("fail" if c["pkg_fail"] else "skip")
            print(
                f"| {pkg} | {c['top_pass']} | {c['top_fail']} | {c['top_skip']} | "
                f"{c['sub_pass']} | {c['sub_fail']} | {c['sub_skip']} | {package} |"
            )
    print(
        f"| **sum across files (not unique)** | **{totals['top_pass']}** | **{totals['top_fail']}** | "
        f"**{totals['top_skip']}** | **{totals['sub_pass']}** | **{totals['sub_fail']}** | "
        f"**{totals['sub_skip']}** | |"
    )
    print()
    print("Do not use the sum row as a unique total: the store glob includes")
    print("sqliteadapter, so its 64 top-level failures already contain the adapter's")
    print("3. The store-glob row is the unique store total; the adapter row is the")
    print("same package run separately. pluginstorage is a separate production")
    print("consumer.")


if __name__ == "__main__":
    main(sys.argv[1:])
