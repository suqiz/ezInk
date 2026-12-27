#!/usr/bin/env python3
"""Create a synthetic schema 5 instance and backup with the supplied baseline binary."""
import argparse
import importlib.util
import json
from pathlib import Path
import sqlite3
import struct
import zlib

spec = importlib.util.spec_from_file_location("benchmark", Path(__file__).with_name("benchmark-v1_2.py"))
benchmark = importlib.util.module_from_spec(spec)
spec.loader.exec_module(benchmark)


def png(color):
    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", 8, 8, 8, 6, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress((b"\0" + bytes([color, 120, 100, 255]) * 8) * 8))
            + chunk(b"IEND", b""))


def upload(site, csrf, cookie, name, color):
    boundary = "synthetic-media-fixture"
    body = (f'--{boundary}\r\nContent-Disposition: form-data; name="csrf"\r\n\r\n{csrf}\r\n'
            f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="{name}"\r\n'
            'Content-Type: image/png\r\n\r\n').encode() + png(color) + f'\r\n--{boundary}--\r\n'.encode()
    site.connection.request("POST", "/admin/media", body, {"Cookie": cookie, "Origin": site.origin,
        "Accept": "application/json", "Content-Type": f"multipart/form-data; boundary={boundary}"})
    response = site.connection.getresponse()
    data = response.read()
    assert response.status == 200, (response.status, data[:100])
    return json.loads(data)["id"]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("directory", type=Path)
    args = parser.parse_args()
    args.directory.mkdir(mode=0o700, parents=True, exist_ok=False)
    site = benchmark.Instance(args.binary.resolve(), args.directory, 0)
    with site.serve():
        cookie, csrf = site.login()
        ids = [upload(site, csrf, cookie, f"IMG_{i}.png", i + 1) for i in range(5)]
        def save(kind, title, body, **extra):
            return json.loads(site.request("/admin/content" + extra.pop("suffix", ""),
                dict(kind=kind, title=title, body=body, date="2025-01-01T08:00:00",
                     language="en", csrf=csrf, **extra), cookie)[2])
        first = save("post", "Tokyo Conference", f"![old](media:{ids[0]})")
        site.request(f"/admin/content/{first['id']}/publish", dict(csrf=csrf, revision=first["revision"]), cookie, 303)
        save("post", "Renamed meeting", f"![new](media:{ids[1]})",
             suffix=f"/{first['id']}", baseline=first["revision"], slug=first["slug"])
        save("page", "Draft page", f"![draft](media:{ids[2]})", slug="draft-page")
        trash = save("post", "Trashed meeting", f"![trash](media:{ids[3]})")
        site.request(f"/admin/content/{trash['id']}/trash",
                     dict(csrf=csrf, baseline=trash["revision"]), cookie, 303)
    with sqlite3.connect(site.root / "private/ezink.db") as db:
        db.execute("INSERT INTO source_media VALUES(?,?,?,?)", ("synthetic", "1", "fixture", ids[2]))
        db.execute("INSERT INTO source_map VALUES(?,?,?,?,?,?)",
                   ("synthetic", "post", "1", first["id"], "fixture", first["revision"]))
    site.command("backup", "--instance", site.root, "--out", args.directory / "schema5.tar.gz")
    print("Synthetic schema 5 instance and backup:", args.directory)


if __name__ == "__main__":
    main()
