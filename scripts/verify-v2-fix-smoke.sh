#!/usr/bin/env bash
set -euo pipefail
binary=$(realpath "${1:?candidate binary required}")
out=${2:?new output directory required}
mkdir -m 700 "$out"
out=$(realpath "$out")
port=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')
python3 - "$out" <<'PY'
import os,struct,zlib,sys,secrets
d=sys.argv[1]
with open(os.path.join(d,"password"),"w") as f:f.write(secrets.token_urlsafe(32))
os.chmod(os.path.join(d,"password"),0o600)
def chunk(t,b):return struct.pack(">I",len(b))+t+b+struct.pack(">I",zlib.crc32(t+b)&0xffffffff)
with open(os.path.join(d,"sample.png"),"wb") as f:
 f.write(b"\x89PNG\r\n\x1a\n"+chunk(b"IHDR",struct.pack(">IIBBBBB",2,2,8,6,0,0,0))+chunk(b"IDAT",zlib.compress(bytes([0,255,0,0,255,0,255,0,255,0,0,0,255,255,255,255,255,255])))+chunk(b"IEND",b""))
PY
"$binary" init --instance "$out/instance" --user writer --password-file "$out/password" --addr "127.0.0.1:$port"
"$binary" serve --instance "$out/instance" > "$out/server.log" 2>&1 &
pid=$!
trap 'kill -TERM "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true' EXIT
for i in $(seq 1 100); do
 if curl -fsS "http://127.0.0.1:$port/healthz" >/dev/null 2>&1; then break; fi
 if ! kill -0 "$pid" 2>/dev/null; then cat "$out/server.log"; exit 1; fi
 sleep .1
done
export EZINK_URL="http://127.0.0.1:$port" EZINK_USER=writer EZINK_PASSWORD_FILE="$out/password" EZINK_IMAGE_FILE="$out/sample.png" EZINK_SCREENSHOTS="$out/screenshots"
node frontend/smoke.mjs --confirm-preview
