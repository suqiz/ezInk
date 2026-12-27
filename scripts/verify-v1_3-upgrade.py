#!/usr/bin/env python3
"""Exercise v1.2 to v1.3 using fresh synthetic instances on loopback only."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import shutil
import sqlite3
import struct
import subprocess
import tempfile
import zlib

spec = importlib.util.spec_from_file_location("benchmark", Path(__file__).with_name("benchmark-v1_2.py"))
benchmark = importlib.util.module_from_spec(spec)
spec.loader.exec_module(benchmark)


def manifest(root):
    return json.loads((root / "current").resolve().parent.joinpath("manifest.json").read_text())


def png():
    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", 8, 8, 8, 6, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress((b"\0" + bytes([40, 120, 100, 160]) * 8) * 8))
            + chunk(b"IEND", b""))


def upload(site, csrf, cookie, name):
    boundary = "ezink-synthetic-boundary"
    body = (f"--{boundary}\r\nContent-Disposition: form-data; name=\"csrf\"\r\n\r\n{csrf}\r\n"
            f"--{boundary}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"{name}\"\r\n"
            "Content-Type: image/png\r\n\r\n").encode() + png() + f"\r\n--{boundary}--\r\n".encode()
    site.connection.request("POST", "/admin/media", body, {
        "Cookie": cookie, "Origin": site.origin, "Accept": "application/json",
        "Content-Type": f"multipart/form-data; boundary={boundary}"})
    response = site.connection.getresponse()
    data = response.read()
    assert response.status == 200, (response.status, data[:150])
    return json.loads(data)["id"]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("old", type=Path)
    parser.add_argument("new", type=Path)
    args = parser.parse_args()
    old, new = args.old.resolve(strict=True), args.new.resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="ezink-v13-upgrade-") as tmp:
        work = Path(tmp)
        site = benchmark.Instance(old, work, 0)
        original = site.root
        with site.serve():
            cookie, csrf = site.login()
            def post(route, **fields):
                return site.request("/admin/" + route, dict(fields, csrf=csrf), cookie, 200)[2]
            def save(**fields):
                return json.loads(post("content", **fields))
            site.request("/admin/categories", dict(csrf=csrf, name="Fieldwork", slug="fieldwork"), cookie, 303)
            used = upload(site, csrf, cookie, "river.png")
            unused = upload(site, csrf, cookie, "unused.png")
            first = save(kind="post", title="River journal", body=f"Published note.\n\n![River](media:{used})",
                         date="2025-01-01T08:00:00", category="1", language="en")
            site.request("/admin/content/1/publish", dict(csrf=csrf, revision=first["revision"]), cookie, 303)
            protected = manifest(original)["id"]
            save(kind="page", title="About", slug="about", body="About the field journal.",
                 date="2025-01-01T08:00:00", language="en")
            site.request("/admin/content/2/publish", dict(csrf=csrf, revision="2"), cookie, 303)
            site.request("/admin/releases/protect", dict(csrf=csrf, id=protected, protect="1"), cookie, 303)
            draft = json.loads(post("content/1", kind="post", title="River journal",
                slug=first["slug"], category="1", body="Private revision",
                date="2025-01-01T08:00:00", baseline=first["revision"], language="en"))
            save(kind="post", title="Unpublished notebook", body="Private only",
                 date="2025-01-01T08:00:00", language="en")
            site.request("/admin/categories", dict(csrf=csrf, id="1", name="Draft fieldwork", slug="fieldwork"), cookie, 303)
            site.request("/admin/settings", dict(csrf=csrf, title="Draft journal", timezone="UTC",
                theme="default", language="en", navigation="About | /about"), cookie, 303)
            for route in ["/archives/1", "/about"]:
                assert b"Private" not in site.request(route)[2]
        before = manifest(original)
        assert before["render_version"] == 5
        old_archive = work / "old.tar.gz"
        site.command("backup", "--instance", original, "--out", old_archive)
        copy = work / "upgraded"
        shutil.copytree(original, copy, symlinks=True)
        site.binary, site.root = new, copy
        # Opening for backup migrates the database without publishing anything.
        pre = work / "pre.tar.gz"
        site.command("backup", "--instance", copy, "--out", pre)
        site.command("backup", "--instance", copy, "--out", work / "repeat.tar.gz")
        assert manifest(copy) == before
        with sqlite3.connect(copy / "private/ezink.db") as db:
            assert db.execute("PRAGMA user_version").fetchone()[0] == 5
            assert db.execute("SELECT current_revision,published_revision FROM content WHERE id=1").fetchone() == (draft["revision"], first["revision"])
            assert db.execute("SELECT count(*) FROM media").fetchone()[0] == 2
            assert db.execute("SELECT protected FROM release_policy WHERE id=?", (protected,)).fetchone()[0] == 1
        for archive, dest in [(old_archive, "from-old"), (pre, "from-pre")]:
            restored = work / dest
            site.command("restore", archive, "--into", restored)
            result = manifest(restored)
            assert result["render_version"] == 6
            assert result["pointers"] == before["pointers"] and result["site"] == before["site"]
        site.command("build", "--instance", copy)
        after = manifest(copy)
        assert after["render_version"] == 6 and after["pointers"] == before["pointers"]
        assert "Private revision" not in (copy / "current/archives/1.html").read_text()
        with site.serve():
            cookie, csrf = site.login()
            for target, current in [(before["id"], after["id"]), (after["id"], before["id"])]:
                site.request("/admin/releases/rollback", dict(csrf=csrf, id=target, **{"from": current},
                    confirm="yes"), cookie, 303)
                assert b"Private revision" not in site.request("/archives/1")[2]
            assert b"Private only" not in site.request("/")[2]
        new_archive = work / "new.tar.gz"
        site.command("backup", "--instance", copy, "--out", new_archive)
        site.command("restore", new_archive, "--into", work / "from-new")
        assert manifest(work / "from-new")["pointers"] == before["pointers"]
        damaged = work / "damaged.tar.gz"
        data = bytearray(old_archive.read_bytes())
        data[-5] ^= 0x80
        damaged.write_bytes(data)
        bad = subprocess.run([new, "restore", damaged, "--into", work / "bad-restore"], capture_output=True)
        assert bad.returncode != 0 and not (work / "bad-restore").exists()
        with sqlite3.connect(copy / "private/ezink.db") as db:
            storage = db.execute("SELECT storage FROM media WHERE id=?", (unused,)).fetchone()[0]
        (copy / "private/media" / storage).write_bytes(b"damaged original")
        bad = subprocess.run([new, "backup", "--instance", copy, "--out", work / "bad-backup.tar.gz"], capture_output=True)
        assert bad.returncode != 0
        print("PASS old instance, old/pre-publish/new backups, schema 5, render 6, drafts, media, rollback/return, corruption")
        print("old sha256", hashlib.sha256(old.read_bytes()).hexdigest())
        print("new sha256", hashlib.sha256(new.read_bytes()).hexdigest())


if __name__ == "__main__":
    main()
