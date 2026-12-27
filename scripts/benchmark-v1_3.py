"""Run from a Linux checkout with Python 3.10+. Creates a fresh, disposable instance.

    python3 scripts/benchmark-v1_3.py /path/to/ezink --browser > result.json
    python3 scripts/benchmark-v1_3.py /path/to/other-build --browser --port PORT

Use the first run's port for both. Browser measurements require the locked
frontend dependencies, Node on PATH and CHROMIUM_PATH if Playwright needs it.
"""

import argparse
import contextlib
import datetime
import gzip
import hashlib
import http.client
import json
import math
import os
from pathlib import Path
import re
import secrets
import selectors
import socket
import statistics
import subprocess
import tempfile
import threading
import time
from concurrent.futures import ThreadPoolExecutor
from urllib.parse import urlencode


def available_memory():
    return int(re.search(r"MemAvailable:\s+(\d+)", Path("/proc/meminfo").read_text())[1])


def memory(pid):
    lines = Path(f"/proc/{pid}/smaps_rollup").read_text()
    return {key: int(re.search(key + r":\s+(\d+)", lines)[1]) for key in ("Rss", "Pss")}


def reads(pid):
    return int(re.search(r"syscr:\s+(\d+)", Path(f"/proc/{pid}/io").read_text())[1])


def article(i):
    if i == 1:
        title = "A year of field observations"
        body = "\n\n".join(
            f"## Survey {n}\n\nThe first count recorded {n + 4} birds near the reeds. "
            f"After sunrise we found {n + 7} on the far bank."
            for n in range(1, 501)
        )
    else:
        name = ("the harbour", "the river", "the station", "the garden")[i % 4]
        title = f"Field notes from {name}, survey {i}"
        body = (
            f"Before dawn I walked to {name} along the old railway. "
            "At this hour the water looks like a sheet of tin. The first shift "
            "of the day has started, but the street is still quiet.\n\n"
            "## Observations\n\n"
            f"We counted **{i + 8}** gulls along the shore. The light was low enough "
            "that I could follow individual birds as they rose over the trees. "
            "At noon the wind changed direction and most of the flock disappeared.\n\n"
            "## Notes on method\n\n"
            "The observer stood on the eastern bank and recorded the highest number "
            "in view at any one time. This avoids counting the same bird twice. "
            "Only complete observations enter the monthly estimate.\n\n"
            "> The best record is the one that another observer can repeat."
        )
    date = datetime.datetime(2020, 1, 1) + datetime.timedelta(days=i)
    return dict(kind="post", title=title, slug=f"field-{i}", body=body,
                date=date.isoformat(), language="en", baseline=0)


def percentiles(values):
    values.sort()
    return {f"p{p}_ms": round(values[math.ceil(len(values) * p / 100) - 1], 4)
            for p in (50, 95, 99)}


class Instance:
    def __init__(self, binary, directory, port):
        self.binary = binary
        self.root = directory / "instance"
        with socket.socket() as probe:
            # Allow two successive runs on the same loopback port after TIME_WAIT.
            probe.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
            probe.bind(("127.0.0.1", port))
            self.port = probe.getsockname()[1]
        self.host = f"127.0.0.1:{self.port}"
        self.origin = f"http://{self.host}"
        self.password = secrets.token_urlsafe(32)
        password_file = directory / "password"
        password_file.touch(mode=0o600)
        password_file.write_text(self.password)
        self.command("init", "--instance", self.root, "--addr", self.host,
                     "--user", "writer", "--password-file", password_file)
        password_file.unlink()

    def command(self, *args):
        start = time.perf_counter()
        subprocess.run([self.binary, *args], check=True, stdout=subprocess.DEVNULL,
                       timeout=120)
        return round((time.perf_counter() - start) * 1000, 3)

    @contextlib.contextmanager
    def serve(self):
        start = time.perf_counter()
        server = subprocess.Popen([self.binary, "serve", "--instance", self.root],
                                  stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
        try:
            with selectors.DefaultSelector() as ready:
                ready.register(server.stderr, selectors.EVENT_READ)
                if not ready.select(30) or f"listening on {self.host}" not in server.stderr.readline().decode():
                    raise RuntimeError("Test server failed to start")
            self.connection = http.client.HTTPConnection(self.host, timeout=60)
            self.request("/healthz")
            startup = round((time.perf_counter() - start) * 1000, 3)
            yield server.pid, startup
        finally:
            server.terminate()
            server.wait(timeout=15)
            server.stderr.close()
            if hasattr(self, "connection"):
                self.connection.close()

    def request(self, path, data=None, cookie="", status=200, connection=None):
        conn = connection or self.connection
        headers = {"Cookie": cookie}
        if data is not None:
            headers.update({"Content-Type": "application/x-www-form-urlencoded",
                            "Origin": self.origin, "Accept": "application/json"})
        start = time.perf_counter()
        conn.request("GET" if data is None else "POST", path,
                     None if data is None else urlencode(data, doseq=True), headers)
        response = conn.getresponse()
        elapsed = (time.perf_counter() - start) * 1000
        body = response.read()
        if response.status != status:
            raise RuntimeError(f"{path}: expected HTTP {status}, got {response.status}")
        return elapsed, response, body

    def login(self):
        _, resp, _ = self.request("/admin/login")
        cookie = resp.getheader("Set-Cookie").split(";")[0]
        form = dict(username="writer", password=self.password, csrf=cookie.split("=")[1])
        _, resp, _ = self.request("/admin/login", form, cookie, 303)
        session = re.search(r"ezink_session=[^;]+", resp.getheader("Set-Cookie"))[0]
        _, _, html = self.request("/admin/content/new?kind=post", cookie=session)
        csrf = re.search(rb'name="csrf" value="([^"]+)"', html)[1].decode()
        return session, csrf

    def build_measured(self):
        start = time.perf_counter()
        process = subprocess.Popen([self.binary, "build", "--instance", self.root],
                                   stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
        peak = 0
        while process.poll() is None:
            try:
                status = Path(f"/proc/{process.pid}/status").read_text()
                match = re.search(r"VmHWM:\s+(\d+)", status)
                if match:
                    peak = max(peak, int(match[1]))
            except FileNotFoundError:
                pass
            time.sleep(.02)
        error = process.stderr.read()
        process.stderr.close()
        if process.returncode:
            raise RuntimeError(error.decode())
        return round((time.perf_counter() - start) * 1000, 3), peak

    def publish(self, first, last):
        with self.serve():
            session, csrf = self.login()
            revisions = []
            for i in range(first, last + 1):
                _, _, data = self.request("/admin/content", dict(article(i), csrf=csrf), session)
                result = json.loads(data)
                revisions.append(f"{result['id']}:{result['revision']}")
            start = time.perf_counter()
            self.request("/admin/publish", dict(csrf=csrf, revision=revisions, kind="post"), session, 303)
            return round((time.perf_counter() - start) * 1000, 3)

    def measure(self, count):
        with self.serve() as (pid, startup):
            time.sleep(0.3)  # Idle sample after startup, before any login.
            result = dict(startup_ms=startup, idle_kib=memory(pid))
            manifest = (self.root / "current").resolve().parent / "manifest.json"
            result["manifest_bytes"] = manifest.stat().st_size
            first, _, html = self.request("/")
            result.update(first_home_ms=round(first, 4), home_bytes=len(html),
                          home_gzip_bytes=len(gzip.compress(html, mtime=0)))
            css_path = re.search(rb'href="(/assets/[^"]+\.css)"', html)[1].decode()
            _, _, css = self.request(css_path)
            result.update(css_bytes=len(css), css_gzip_bytes=len(gzip.compress(css, mtime=0)))
            page = f"/archives/{count}"
            before = reads(pid)
            for name, route in (("home", "/"), ("article", page)):
                result[name] = percentiles([self.request(route)[0] for _ in range(50)])
            result["read_syscalls_per_request"] = (reads(pid) - before) / 100
            result["after_public_kib"] = memory(pid)
            fresh = []
            for _ in range(10):
                connection = http.client.HTTPConnection(self.host, timeout=10)
                try:
                    fresh.append(self.request("/", connection=connection)[0])
                finally:
                    connection.close()
            result["new_connection_home"] = percentiles(fresh)
            result["missing_asset"] = percentiles([
                self.request("/assets/missing.css", status=404)[0] for _ in range(10)
            ])

            def worker(_):
                conn = http.client.HTTPConnection(self.host, timeout=10)
                try:
                    self.request("/", connection=conn)
                    return [self.request(page, connection=conn)[0] for _ in range(40)]
                finally:
                    conn.close()

            with ThreadPoolExecutor(max_workers=4) as pool:
                result["article_4_connections"] = percentiles(
                    [v for values in pool.map(worker, range(4)) for v in values]
                )
            session, _ = self.login()
            _, _, dashboard = self.request("/admin/", cookie=session)
            result["dashboard_bytes"] = len(dashboard)
            result["dashboard"] = percentiles([
                self.request("/admin/", cookie=session)[0] for _ in range(10)
            ])
            for name, route in (("media", "/admin/media"), ("releases", "/admin/releases")):
                result[name] = percentiles([self.request(route, cookie=session)[0] for _ in range(10)])
            result["after_admin_kib"] = memory(pid)
            _, _, editor = self.request("/admin/content/new?kind=post", cookie=session)
            scripts = re.findall(rb'<script [^>]*src="(/admin/[^"]+)"', editor)
            result["editor_js_bytes"] = sum(len(self.request(path.decode())[2]) for path in scripts)
            return result

    def browser(self):
        if available_memory() < 480 * 1024:
            raise RuntimeError("Less than 480 MiB available before browser launch")
        with self.serve():
            script = Path(__file__).with_suffix(".mjs")
            result = subprocess.run(["node", script, self.origin], input=self.password,
                                    capture_output=True, text=True, timeout=90)
            if result.returncode:
                raise RuntimeError(result.stderr)
            return json.loads(result.stdout)

    def switch_probe(self):
        with self.serve():
            cookie, csrf = self.login()
            _, _, body = self.request("/admin/content", dict(article(1001), csrf=csrf), cookie)
            draft = json.loads(body)
            stop = threading.Event()
            ready = threading.Barrier(5)

            def reader():
                connection = http.client.HTTPConnection(self.host, timeout=60)
                values = []
                try:
                    self.request("/", connection=connection)
                    ready.wait()
                    while not stop.is_set() and len(values) < 10000:
                        values.append(self.request("/", connection=connection)[0])
                finally:
                    connection.close()
                return values

            with ThreadPoolExecutor(max_workers=4) as pool:
                readers = [pool.submit(reader) for _ in range(4)]
                ready.wait()
                try:
                    self.request("/admin/content/" + str(draft["id"]) + "/publish",
                                 dict(csrf=csrf, revision=draft["revision"]), cookie, 303)
                    first = self.request("/")[0]
                    second = self.request("/")[0]
                finally:
                    stop.set()
                values = [v for future in readers for v in future.result()]
            return dict(first_ms=round(first, 4), second_ms=round(second, 4),
                        concurrent_samples=len(values), concurrent=percentiles(values))

    def archive(self):
        archive = self.root.parent / "backup.tar.gz"
        backup_ms = self.command("backup", "--instance", self.root, "--out", archive)
        restore_ms = self.command("restore", archive, "--into", self.root.parent / "restored")
        return dict(backup_ms=backup_ms, restore_ms=restore_ms, archive_bytes=archive.stat().st_size)

    def release_bytes(self):
        return sum(p.stat().st_blocks * 512 for p in (self.root / "releases").rglob("*"))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--port", type=int, default=0)
    parser.add_argument("--browser", action="store_true")
    args = parser.parse_args()
    if available_memory() < 350 * 1024:
        raise RuntimeError("Less than 350 MiB available")
    binary = args.binary.resolve(strict=True)
    os.environ["GOMAXPROCS"] = "4"
    result = dict(version=subprocess.check_output([binary, "version"], text=True).strip(),
                  binary_bytes=binary.stat().st_size,
                  binary_sha256=hashlib.sha256(binary.read_bytes()).hexdigest(),
                  fixture_sha256=hashlib.sha256(json.dumps([article(i) for i in range(1, 1001)]).encode()).hexdigest())
    with tempfile.TemporaryDirectory(prefix="ezink-benchmark-", dir="/tmp") as directory:
        site = Instance(binary, Path(directory), args.port)
        result["port"] = site.port
        for first, count in [(1, 100), (101, 1000)]:
            batch = site.publish(first, count)
            before = site.release_bytes()
            measured = [site.build_measured() for _ in range(3)]
            builds = [v[0] for v in measured]
            result[count] = dict(batch_ms=batch, build_ms=builds, build_peak_rss_kib=max(v[1] for v in measured), build_median_ms=statistics.median(builds),
                                 repeated_release_bytes=site.release_bytes() - before,
                                 total_release_bytes=site.release_bytes(), **site.measure(count))
        result["backup"] = site.archive()
        result["switch"] = site.switch_probe()
        if args.browser:
            result["browser"] = site.browser()
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
