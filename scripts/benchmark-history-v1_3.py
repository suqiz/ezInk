#!/usr/bin/env python3
"""Measure a current asset and its historical fallback across a version upgrade."""
import argparse
import importlib.util
import json
from pathlib import Path
import re
import tempfile

spec = importlib.util.spec_from_file_location("benchmark", Path(__file__).with_name("benchmark-v1_3.py"))
benchmark = importlib.util.module_from_spec(spec)
spec.loader.exec_module(benchmark)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("old", type=Path)
    parser.add_argument("new", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="ezink-history-bench-") as tmp:
        site = benchmark.Instance(args.old.resolve(strict=True), Path(tmp), 0)
        site.publish(1, 1)
        with site.serve():
            html = site.request("/")[2]
            old_path = re.search(rb'href="(/assets/[^"]+\.css)"', html)[1].decode()
            old_bytes = site.request(old_path)[2]
            current = benchmark.percentiles([site.request(old_path)[0] for _ in range(50)])
        site.binary = args.new.resolve(strict=True)
        site.command("build", "--instance", site.root)
        with site.serve():
            html = site.request("/")[2]
            new_path = re.search(rb'href="(/assets/[^"]+\.css)"', html)[1].decode()
            assert old_path != new_path
            first, _, data = site.request(old_path)
            assert data == old_bytes
            historical = benchmark.percentiles([site.request(old_path)[0] for _ in range(50)])
            absent = "/assets/" + "0" * 64 + "/style.css"
            missing = benchmark.percentiles([site.request(absent, status=404)[0] for _ in range(50)])
        print(json.dumps(dict(old_current=current, new_first_historical_ms=round(first, 4),
                              new_historical=historical, new_missing_fingerprint=missing), indent=2))


if __name__ == "__main__":
    main()
