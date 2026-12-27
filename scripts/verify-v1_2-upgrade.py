#!/usr/bin/env python3
"""Check both sides of an upgrade using only a newly created synthetic instance."""
import json
from pathlib import Path
import secrets
import shutil
import socket
import sqlite3
import subprocess
import sys
import tempfile

old, new = [Path(name).resolve() for name in sys.argv[1:3]]

def run(binary, *args):
    subprocess.run([binary, *args], check=True)

def current(root):
    return json.loads((root / "current").resolve().parent.joinpath("manifest.json").read_text())

with tempfile.TemporaryDirectory(prefix="ezink-upgrade-") as tmp:
    root = Path(tmp)
    pw = root / "password"
    pw.write_text(secrets.token_urlsafe(32))
    pw.chmod(0o600)
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        addr = "127.0.0.1:" + str(sock.getsockname()[1])
    original = root / "source"
    run(old, "init", "--instance", original, "--addr", addr, "--password-file", pw)
    pw.unlink()
    with sqlite3.connect(original / "private/ezink.db") as db:
        assert db.execute("PRAGMA user_version").fetchone()[0] == 3
        db.execute("INSERT INTO content(public_id,kind,current_revision,published_revision) VALUES (73,'post',1,1)")
        db.execute("""INSERT INTO revisions VALUES(1,1,'Field journal','field-journal','A river at dawn.',
                      '','en','2025-12-31T20:55:00Z','2026-01-01T00:00:00Z')""")
        db.execute("INSERT INTO revisions SELECT 2,content_id,title,slug,'Private notes',summary,language,date,created FROM revisions WHERE id=1")
        db.execute("UPDATE content SET current_revision=2 WHERE id=1")
    # The old CLI reconciles the current manifest before building. Seed the
    # initial pointer in the disposable fixture, matching its database row.
    manifest_path = (original / "current").resolve().parent / "manifest.json"
    seed = current(original)
    seed["pointers"] = {"1": 1}
    raw = json.dumps(seed, indent=2)
    manifest_path.write_text(raw)
    with sqlite3.connect(original / "private/ezink.db") as db:
        db.execute("UPDATE releases SET manifest=? WHERE id=?", (raw, seed["id"]))
    run(old, "build", "--instance", original)
    before = current(original)
    # Stock rc.3 used renderer 3, while rc.3+deploy.1 used renderer 4.
    renderer = before["render_version"]
    assert renderer in (3, 4), renderer
    run(old, "backup", "--instance", original, "--out", root / "old.tgz")
    run(new, "restore", root / "old.tgz", "--into", root / "restored-old")
    copy = root / "upgraded"
    shutil.copytree(original, copy, symlinks=True)
    for _ in range(2):
        run(new, "backup", "--instance", copy, "--out", root / ("before-" + secrets.token_hex(4) + ".tgz"))
    assert current(copy) == before
    assert len(list((copy / "backups").glob("pre-migration-*.db"))) == 1
    with sqlite3.connect(copy / "private/ezink.db") as db:
        assert db.execute("PRAGMA user_version").fetchone()[0] == 4
        assert db.execute("SELECT current_revision,published_revision FROM content").fetchone() == (2, 1)
    run(new, "build", "--instance", copy)
    after = current(copy)
    assert after["render_version"] == 5
    assert "/archives/73" in after["routes"]
    assert "Private notes" not in (copy / "current/archives/73.html").read_text()
    for archive in [*root.glob("before-*.tgz"), root / "new.tgz"]:
        if not archive.exists():
            run(new, "backup", "--instance", copy, "--out", archive)
        restored = root / archive.stem
        run(new, "restore", archive, "--into", restored)
        assert current(restored)["files"] == after["files"]
        assert current(restored)["pointers"] == before["pointers"]
        assert current(restored)["site"] == before["site"]
    run(old, "restore", root / "old.tgz", "--into", root / "rollback")
    assert current(root / "rollback")["files"] == before["files"]
    print(f"PASS schema 3 to 4, repeat startup, v{renderer} and v5 restore, URL, draft and paired rollback")
