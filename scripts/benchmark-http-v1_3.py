#!/usr/bin/env python3
"""Repeat loopback HTTP measurements on matching 1,000-post installations."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import http.client
import importlib.util
import json
from pathlib import Path
import tempfile

spec = importlib.util.spec_from_file_location("benchmark", Path(__file__).with_name("benchmark-v1_3.py"))
benchmark = importlib.util.module_from_spec(spec)
spec.loader.exec_module(benchmark)


def sample(site):
    with site.serve():
        session, _ = site.login()
        routes = {"home": "/", "article": "/archives/1000", "dashboard": "/admin/",
                  "releases": "/admin/releases"}
        result = {}
        for name, route in routes.items():
            cookie = session if route.startswith("/admin/") else ""
            site.request(route, cookie=cookie)
            result[name] = benchmark.percentiles([site.request(route, cookie=cookie)[0] for _ in range(500)])

        def worker(_):
            conn = http.client.HTTPConnection(site.host, timeout=30)
            try:
                site.request("/", connection=conn)
                return [site.request("/archives/1000", connection=conn)[0] for _ in range(100)]
            finally:
                conn.close()

        with ThreadPoolExecutor(max_workers=4) as pool:
            result["article_4_connections"] = benchmark.percentiles(
                [value for values in pool.map(worker, range(4)) for value in values])
        return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("old", type=Path)
    parser.add_argument("new", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="ezink-http-bench-") as tmp:
        root = Path(tmp)
        sites = {}
        port = 0
        for name, binary in (("old", args.old), ("new", args.new)):
            directory = root / name
            directory.mkdir()
            sites[name] = benchmark.Instance(binary.resolve(strict=True), directory, port)
            port = sites[name].port
            sites[name].publish(1, 1000)
        result = {"port": port, "rounds": {"old": [], "new": []}}
        for _ in range(3):
            for name in ("old", "new"):
                result["rounds"][name].append(sample(sites[name]))
        print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
