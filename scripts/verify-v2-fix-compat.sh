#!/usr/bin/env bash
set -euo pipefail
# Arguments are a trusted synthetic v2 archive, the new binary and a new output directory.
archive=$(realpath "${1:?old synthetic archive required}")
binary=$(realpath "${2:?new binary required}")
out=${3:?new output directory required}
mkdir -m 700 "$out"
"$binary" restore "$archive" --into "$out/restored-v2"
"$binary" export markdown --instance "$out/restored-v2" --out "$out/markdown-v2"
# Restore the historical snapshot into a separate copy without publishing.
cp -a "$out/restored-v2" "$out/upgraded"
# Restore a second copy directly from the old archive to retain its old current release.
"$binary" restore "$archive" --into "$out/unpublished"
# The restored-v2 instance is rebuilt during restore. Set current back to the archived release
# only in this disposable copy before exercising the upgrade-without-publish path.
python3 - "$archive" "$out/unpublished" <<'PY'
import json,os,sys,tarfile
with tarfile.open(sys.argv[1]) as t:
    m=json.load(t.extractfile("manifest.json"))
root=sys.argv[2]
current=os.path.join(root,"current")
os.unlink(current)
os.symlink("releases/"+m["current_release"]+"/public",current)
PY
# Recovery synchronizes the database pointers with the selected historical release.
# The offline backup reads the current snapshot directly.
"$binary" backup --instance "$out/unpublished" --out "$out/upgraded-before-publish.tar.gz"
"$binary" restore "$out/upgraded-before-publish.tar.gz" --into "$out/restored-before-publish"
"$binary" build --instance "$out/upgraded"
"$binary" backup --instance "$out/upgraded" --out "$out/new.tar.gz"
"$binary" restore "$out/new.tar.gz" --into "$out/restored-new"
"$binary" export markdown --instance "$out/restored-new" --out "$out/markdown-new"
python3 - "$out" <<'PY'
import json,os,sys,tarfile
from html.parser import HTMLParser
root=sys.argv[1]
def manifest(name):
    with tarfile.open(os.path.join(root,name)) as t:return json.load(t.extractfile("manifest.json"))
old=manifest("upgraded-before-publish.tar.gz")
new=manifest("new.tar.gz")
def release(root,identifier):
    with open(os.path.join(root,"releases",identifier,"manifest.json")) as f:return json.load(f)
historical=release(os.path.join(root,"unpublished"),old["current_release"])
modern=release(os.path.join(root,"upgraded"),new["current_release"])
assert historical.get("render_version")==2, historical.get("render_version")
assert modern.get("render_version")==5, modern.get("render_version")
class Images(HTMLParser):
    def __init__(self):super().__init__();self.alts=[]
    def handle_starttag(self,tag,attrs):
        if tag=="img":self.alts.append(dict(attrs).get("alt"))
p=Images()
public=os.path.join(root,"restored-new","current")
with open(os.path.join(public,"archives","1.html")) as f:p.feed(f.read())
assert p.alts==["街角（北京） · A & B","山野笔记，清晨。"],p.alts
print("PASS v2 archive, upgraded before publish, v5 archive, alt",p.alts)
PY
