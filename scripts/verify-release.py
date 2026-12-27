#!/usr/bin/env python3
"""Exercise a release binary in a new temporary instance on loopback."""
import http.cookiejar
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import socket
import struct
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import zlib

binary = str(Path(sys.argv[1]).resolve())

def command(*args, check=True):
    return subprocess.run([binary, *map(str, args)], capture_output=True, text=True, check=check)

def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]

def start(instance, base):
    proc = subprocess.Popen([binary, "serve", "--instance", str(instance)],
                            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    for _ in range(100):
        if proc.poll() is not None:
            raise RuntimeError("server exited")
        try:
            with urllib.request.urlopen(base + "/healthz", timeout=1) as response:
                if response.status == 200:
                    return proc
        except OSError:
            time.sleep(.1)
    proc.terminate()
    proc.wait()
    raise RuntimeError("server did not start")

def stop(proc):
    proc.terminate()
    proc.wait(timeout=15)

with tempfile.TemporaryDirectory(prefix="ezink release test ") as tmp:
    root = Path(tmp)
    password = root / "password"
    password.write_text(secrets.token_urlsafe(32) + "\n")
    password.chmod(0o600)
    instance = root / "instance with spaces"
    port = free_port()
    addr = f"127.0.0.1:{port}"
    base = "http://" + addr
    command("init", "--instance", instance, "--addr", addr, "--password-file", password)
    assert command("init", "--instance", instance, "--addr", addr, "--password-file", password, check=False).returncode
    jar = http.cookiejar.CookieJar()
    client = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
    def get(path):
        with client.open(base + path, timeout=5) as r:
            return r.read().decode()
    def post(path, fields):
        data = urllib.parse.urlencode(fields).encode()
        req = urllib.request.Request(base + path, data=data, headers={"Origin": base})
        with client.open(req, timeout=10) as r:
            return r.read().decode()
    def upload(csrf):
        def chunk(kind, data):
            return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))
        png = (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", 2, 2, 8, 2, 0, 0, 0))
               + chunk(b"IDAT", zlib.compress(b"\0\xff\0\0\0\xff\0" * 2)) + chunk(b"IEND", b""))
        boundary = "ezink-release-" + secrets.token_hex(12)
        body = (f'--{boundary}\r\nContent-Disposition: form-data; name="csrf"\r\n\r\n{csrf}\r\n'
                f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="sample.png"\r\n'
                'Content-Type: image/png\r\n\r\n').encode() + png + f"\r\n--{boundary}--\r\n".encode()
        req = urllib.request.Request(base + "/admin/media", data=body, headers={
            "Origin": base, "Accept": "application/json",
            "Content-Type": f"multipart/form-data; boundary={boundary}"})
        with client.open(req, timeout=10) as response:
            media_id = json.load(response)["id"]
        with client.open(base + "/admin/media/" + media_id + "/original", timeout=5) as response:
            assert hashlib.sha256(response.read()).digest() == hashlib.sha256(png).digest()
        return media_id
    proc = start(instance, base)
    try:
        html = get("/admin/login")
        csrf = re.search(r'name="csrf" value="([^"]+)"', html).group(1)
        html = post("/admin/login", {"csrf": csrf, "username": "admin", "password": password.read_text().strip()})
        csrf = re.search(r'name="csrf" value="([^"]+)"', html).group(1)
        media_id = upload(csrf)
        html = post("/admin/content", {"csrf": csrf, "kind": "post", "title": "Release test",
                    "slug": "release-test", "body": f"Release marker\n\n![Sample](media:{media_id})",
                    "date": "2026-01-01T00:00:00"})
        assert "Release test" in html
        post("/admin/content/1/publish", {"csrf": csrf, "revision": "1"})
        public = get("/archives/1")
        assert "Release marker" in public
        image = re.search(r'<img[^>]+src="(/media/[^"]+)"[^>]+alt="Sample"|<img[^>]+alt="Sample"[^>]+src="(/media/[^"]+)"', public)
        assert image, "published image missing"
        with client.open(base + (image.group(1) or image.group(2)), timeout=5) as response:
            assert response.status == 200 and response.headers.get_content_type() == "image/png"
        assert command("backup", "--instance", instance, "--out", root / "busy.tgz", check=False).returncode
    finally:
        stop(proc)
    archive = root / "backup.tgz"
    command("backup", "--instance", instance, "--out", archive)
    restored = root / "restored"
    command("restore", archive, "--into", restored)
    command("export", "markdown", "--instance", restored, "--out", root / "export")
    proc = start(restored, base)
    try:
        assert get("/archives/1") == public
        assert "Log in" in get("/admin/login")
    finally:
        stop(proc)
    print("Release acceptance passed: init, login, upload, original checksum, publish, lock, backup, restore, export and restart.")
