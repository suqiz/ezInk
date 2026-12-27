#!/usr/bin/env python3
"""Verify schema 5 upgrade and archive recovery with isolated synthetic sites."""
import argparse
import hashlib
import json
from pathlib import Path
import sqlite3
import subprocess
import tempfile


def run(binary, *args):
    subprocess.run([binary, *map(str, args)], check=True, stdout=subprocess.DEVNULL)


def snapshot(root):
    with sqlite3.connect(root / "private/ezink.db") as db:
        result = {}
        for table, columns in {
            "media": "id,original,storage,mime,width,height,digest,original_available",
            "revision_media": "revision_id,media_id",
            "source_media": "source,source_id,digest,media_id",
            "source_map": "source,kind,source_id,content_id,digest,baseline",
            "content": "id,public_id,kind,current_revision,published_revision,deleted_at",
            "revisions": "id,content_id,title,slug,body,summary,language,date,created",
        }.items():
            result[table] = sorted(db.execute(f"SELECT {columns} FROM {table}").fetchall(), key=repr)
    result["sources"] = {p.name: hashlib.sha256(p.read_bytes()).hexdigest()
                         for p in (root / "private/media").iterdir() if p.is_file() and not p.name.startswith(("v-", "thumb-"))}
    result["public"] = {str(p.relative_to(root / "current")): hashlib.sha256(p.read_bytes()).hexdigest()
                        for p in (root / "current").rglob("*") if p.is_file()}
    return result


def library(root):
    with sqlite3.connect(root / "private/ezink.db") as db:
        return [db.execute(sql).fetchall() for sql in (
            "SELECT * FROM media_library ORDER BY media_id",
            "SELECT * FROM collections ORDER BY id",
            "SELECT * FROM collection_media ORDER BY collection_id,media_id")]


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("old", type=Path)
    p.add_argument("new", type=Path)
    args = p.parse_args()
    old, new = args.old.resolve(), args.new.resolve()
    with tempfile.TemporaryDirectory(prefix="ezink-media-upgrade-") as tmp:
        root = Path(tmp)
        fixture = root / "fixture"
        subprocess.run(["python3", str(Path(__file__).with_name("seed-media-fixture.py")), str(old), str(fixture)], check=True)
        original = fixture / "instance"
        before = snapshot(original)
        with sqlite3.connect(original / "private/ezink.db") as db:
            assert db.execute("PRAGMA user_version").fetchone()[0] == 5
        run(new, "media-backfill", "--instance", original)
        assert snapshot(original) == before
        with sqlite3.connect(original / "private/ezink.db") as db:
            for storage, size in db.execute("SELECT storage,source_bytes FROM media JOIN media_library ON media.id=media_id"):
                assert size == (original / "private/media" / storage).stat().st_size
        restored = root / "restored-old"
        run(new, "restore", fixture / "schema5.tar.gz", "--into", restored)
        assert snapshot(restored) == before, "old archive changed content, source or public files"
        run(new, "media-backfill", "--instance", restored)
        run(new, "media-backfill", "--instance", restored)
        with sqlite3.connect(restored / "private/ezink.db") as db:
            assert db.execute("PRAGMA user_version").fetchone()[0] == 7
            assert db.execute("SELECT count(*) FROM media_library WHERE source_bytes IS NULL").fetchone()[0] == 0
            mid = db.execute("SELECT id FROM media ORDER BY id LIMIT 1").fetchone()[0]
            db.execute("UPDATE media_library SET display_name=?,description=? WHERE media_id=?", ("东京会议", "私有备注", mid))
            cid = db.execute("INSERT INTO collections(name) VALUES(?)", ("会议",)).lastrowid
            db.execute("INSERT INTO collection_media VALUES(?,?)", (cid, mid))
        assert snapshot(restored) == before, "organizing images changed content or public output"
        expected = library(restored)
        archive = root / "new.tar.gz"
        run(new, "backup", "--instance", restored, "--out", archive)
        again = root / "restored-new"
        run(new, "restore", archive, "--into", again)
        assert snapshot(again) == before
        assert library(again) == expected
        export = root / "export"
        run(new, "export", "markdown", "--instance", again, "--out", export)
        data = json.loads((export / "media-library.json").read_text())
        assert any(i["id"] == mid and i["description"] == "私有备注" and i["collections"] == [cid] for i in data["images"])
        assert any(c["name"] == "会议" for c in data["collections"])
        assert (export / "site.json").exists()
        print("PASS schema 5 archive, schema 7 restart/backfill, sources, references, imports, public files, new archive and private export")


if __name__ == "__main__":
    main()
