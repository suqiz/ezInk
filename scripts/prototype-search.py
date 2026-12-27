#!/usr/bin/env python3
"""Measure a title/summary index from the synthetic benchmark corpus only."""
import gzip
import importlib.util
import json
from pathlib import Path

spec = importlib.util.spec_from_file_location("benchmark", Path(__file__).with_name("benchmark-v1_2.py"))
benchmark = importlib.util.module_from_spec(spec)
spec.loader.exec_module(benchmark)
entries = [{"title": a["title"], "summary": a["body"].split("\n", 1)[0][:160],
            "url": f"/archives/{i}"} for i in range(1, 1001) for a in [benchmark.article(i)]]
entries.append({"title": "从河岸观察潮水", "summary": "清晨的观测记录", "url": "/archives/1001"})
raw = json.dumps(entries, ensure_ascii=False, separators=(",", ":")).encode()
assert any("潮水" in e["title"] for e in entries)
assert any("HARBOUR".casefold() in e["title"].casefold() for e in entries)
print(json.dumps({"entries": len(entries), "utf8_bytes": len(raw),
                  "gzip_bytes": len(gzip.compress(raw, mtime=0))}, indent=2))
