#!/usr/bin/env python3
"""Measure synthetic media uploads in fresh loopback instances."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import sqlite3
import tempfile
import time

spec = importlib.util.spec_from_file_location("benchmark", Path(__file__).with_name("benchmark-v1_2.py"))
benchmark = importlib.util.module_from_spec(spec)
spec.loader.exec_module(benchmark)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("fixtures", type=Path)
    args = parser.parse_args()
    result = {}
    with tempfile.TemporaryDirectory(prefix="ezink-media-bench-") as tmp:
        site = benchmark.Instance(args.binary.resolve(strict=True), Path(tmp), 0)
        with site.serve():
            cookie, csrf = site.login()
            for name in ("photo.jpg", "oriented.jpg", "screenshot.png", "transparent.png", "small.png"):
                raw = (args.fixtures / name).read_bytes()
                boundary = "ezink-media-benchmark"
                mime = "image/jpeg" if name.endswith(".jpg") else "image/png"
                body = (f"--{boundary}\r\nContent-Disposition: form-data; name=\"csrf\"\r\n\r\n{csrf}\r\n"
                        f"--{boundary}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"{name}\"\r\n"
                        f"Content-Type: {mime}\r\n\r\n").encode() + raw + f"\r\n--{boundary}--\r\n".encode()
                start = time.perf_counter()
                site.connection.request("POST", "/admin/media", body, {"Cookie": cookie, "Origin": site.origin,
                    "Accept": "application/json", "Content-Type": f"multipart/form-data; boundary={boundary}"})
                response = site.connection.getresponse()
                data = response.read()
                elapsed = (time.perf_counter() - start) * 1000
                assert response.status == 200, response.status
                media_id = json.loads(data)["id"]
                original = site.request("/admin/media/" + media_id + "/original", cookie=cookie)[2]
                assert hashlib.sha256(original).digest() == hashlib.sha256(raw).digest()
                with sqlite3.connect(site.root / "private/ezink.db") as db:
                    width, height = db.execute("SELECT width,height FROM media WHERE id=?", (media_id,)).fetchone()
                    variants = db.execute("SELECT role,width,height,storage FROM media_variants WHERE media_id=?", (media_id,)).fetchall()
                result[name] = dict(original_bytes=len(raw), width=width, height=height, upload_ms=round(elapsed, 2),
                    variants=[dict(role=role, width=w, height=h, bytes=(site.root / "private/media" / storage).stat().st_size)
                              for role, w, h, storage in variants])
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
