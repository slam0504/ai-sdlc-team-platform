#!/usr/bin/env python3
"""Convert `go test -json` output into standard JUnit XML for ac_trace.py."""

import json
import sys
import xml.etree.ElementTree as ET
from collections import defaultdict
from pathlib import Path


def main() -> int:
    if len(sys.argv) != 2:
        sys.stderr.write("usage: go-test-junit.py <output.xml>\n")
        return 2

    out_path = Path(sys.argv[1])
    outputs: dict[tuple[str, str], list[str]] = defaultdict(list)
    results: dict[tuple[str, str], tuple[str, float]] = {}
    pkg_failures: dict[str, list[str]] = defaultdict(list)

    for raw in sys.stdin:
        line = raw.strip()
        if not line:
            continue
        try:
            ev = json.loads(line)
        except json.JSONDecodeError:
            continue
        pkg = ev.get("Package", "")
        test = ev.get("Test", "")
        action = ev.get("Action", "")
        out = ev.get("Output", "")
        if test:
            key = (pkg, test)
            if action == "output" and out:
                outputs[key].append(out)
            elif action in ("pass", "fail", "skip"):
                results[key] = (action, float(ev.get("Elapsed", 0.0)))
        else:
            if action == "output" and out:
                pkg_failures[pkg].append(out)
            elif action == "fail" and not any(p == pkg for p, _ in results):
                results[(pkg, "PackageBuildOrInit")] = ("fail", float(ev.get("Elapsed", 0.0)))
                outputs[(pkg, "PackageBuildOrInit")] = pkg_failures[pkg]

    suites = ET.Element("testsuites")
    by_pkg: dict[str, list[tuple[str, str, float]]] = defaultdict(list)
    for (pkg, test), (status, elapsed) in sorted(results.items()):
        # Skip Go subtests (containing '/') if parent test exists only when not explicitly named S1MVP_
        if "/" in test and "S1MVP_" not in test:
            continue
        by_pkg[pkg].append((test, status, elapsed))

    for pkg, cases in sorted(by_pkg.items()):
        failures = sum(1 for _, st, _ in cases if st == "fail")
        skipped = sum(1 for _, st, _ in cases if st == "skip")
        suite = ET.SubElement(
            suites,
            "testsuite",
            name=pkg,
            tests=str(len(cases)),
            failures=str(failures),
            skipped=str(skipped),
        )
        for test, status, elapsed in cases:
            tc = ET.SubElement(
                suite,
                "testcase",
                classname=pkg,
                name=test,
                time=f"{elapsed:.4f}",
            )
            log_text = "".join(outputs.get((pkg, test), []))
            if status == "fail":
                summary = f"{test} failed"
                for ln in log_text.splitlines():
                    stripped = ln.strip()
                    if stripped and not stripped.startswith("=== RUN") and not stripped.startswith("--- FAIL"):
                        summary = stripped[:240]
                        break
                fail_el = ET.SubElement(tc, "failure", type="fail", message=summary)
                fail_el.text = log_text
            elif status == "skip":
                skip_el = ET.SubElement(tc, "skipped", type="skip", message=log_text.strip()[:300])
                skip_el.text = log_text

    out_path.parent.mkdir(parents=True, exist_ok=True)
    ET.ElementTree(suites).write(out_path, encoding="utf-8", xml_declaration=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
