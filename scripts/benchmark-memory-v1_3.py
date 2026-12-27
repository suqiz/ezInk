#!/usr/bin/env python3
"""Sample process memory through a synthetic 1,000-post editing session."""
import argparse
import importlib.util
import json
import os
from pathlib import Path
import re
import tempfile
import time

spec = importlib.util.spec_from_file_location("benchmark", Path(__file__).with_name("benchmark-v1_3.py"))
benchmark = importlib.util.module_from_spec(spec)
spec.loader.exec_module(benchmark)


def sample(site, photo):
    site.publish(1, 1000)
    results = {}
    with site.serve() as (pid, _):
        def memory():
            values = benchmark.memory(pid)
            status = Path(f"/proc/{pid}/status").read_text()
            values["VmHWM"] = int(re.search(r"VmHWM:\s+(\d+)", status)[1])
            return values

        time.sleep(.3)
        results["idle"] = memory()
        for _ in range(300):
            site.request("/archives/1000")
        results["public"] = memory()
        cookie, csrf = site.login()
        for route in ("/admin/", "/admin/media", "/admin/releases", "/admin/content/1"):
            site.request(route, cookie=cookie)
        results["admin"] = memory()
        for i in range(3):
            boundary = "ezink-memory-test"
            raw = photo.read_bytes()
            body = (f"--{boundary}\r\nContent-Disposition: form-data; name=\"csrf\"\r\n\r\n{csrf}\r\n"
                    f"--{boundary}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"photo-{i}.jpg\"\r\n"
                    "Content-Type: image/jpeg\r\n\r\n").encode() + raw + f"\r\n--{boundary}--\r\n".encode()
            site.connection.request("POST", "/admin/media", body, {"Cookie": cookie, "Origin": site.origin,
                "Accept": "application/json", "Content-Type": f"multipart/form-data; boundary={boundary}"})
            response = site.connection.getresponse()
            data = response.read()
            assert response.status == 200
            media_id = json.loads(data)["id"]
            site.request("/admin/media/" + media_id, cookie=cookie)
        results["media"] = memory()
        draft = json.loads(site.request("/admin/content", dict(csrf=csrf, kind="post", title="Media memory",
            slug="media-memory", language="en", body=f"![Field photo](media:{media_id})",
            date="2025-01-01T10:00:00"), cookie)[2])
        for _ in range(3):
            site.request(f"/admin/content/{draft['id']}/publish", dict(csrf=csrf, revision=draft["revision"]), cookie, 303)
        html = site.request(f"/archives/{draft.get('public_id', draft['id'])}")[2]
        image = re.search(rb'src="(/media/[^"]+)"', html)[1].decode()
        for _ in range(100):
            site.request(image)
        results["after_publish_and_images"] = memory()
        time.sleep(1)
        results["after_idle"] = memory()
    return results


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("old", type=Path)
    parser.add_argument("new", type=Path)
    parser.add_argument("photo", type=Path)
    args = parser.parse_args()
    os.environ["GOMAXPROCS"] = "4"
    with tempfile.TemporaryDirectory(prefix="ezink-memory-bench-") as tmp:
        root = Path(tmp)
        result = {}
        port = 0
        for name, binary in (("old", args.old), ("new", args.new)):
            directory = root / name
            directory.mkdir()
            site = benchmark.Instance(binary.resolve(strict=True), directory, port)
            port = site.port
            result[name] = sample(site, args.photo)
        print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
