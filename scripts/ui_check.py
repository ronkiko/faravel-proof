"""Local Chromium UI regressions. Fixture only: no chain, credentials or real writes."""
import base64
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import signal
import subprocess
import tempfile
from threading import Event, Thread
from urllib.parse import urlparse
from urllib.request import urlopen

from browser_check import CDP, ROOT


class Fixture(BaseHTTPRequestHandler):
    status = "absent"
    remaining = 10
    failure = 0
    send_failure = False
    requests = []
    held = None
    entered = Event()
    release = Event()

    def log_message(self, *args):
        pass

    def respond(self, code, body, content_type="application/json"):
        if not isinstance(body, bytes):
            body = json.dumps(body).encode()
        self.send_response(code)
        self.send_header("Content-Type", content_type)
        self.send_header("Cache-Control", "no-store")
        self.send_header("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        cls = type(self)
        cls.requests.append(("GET", self.path, None))
        if self.path == "/proof/api/config":
            self.respond(200, {"chain": 10005, "contract": "0x" + "1" * 40,
                              "wallet": "0x" + "2" * 40, "dailyLimit": 10, "remaining": cls.remaining})
        elif self.path.startswith("/proof/api/proofs/"):
            digest = self.path.rsplit("/", 1)[1]
            status = cls.status
            failure = cls.failure
            if digest == cls.held:
                cls.entered.set()
                cls.release.wait(15)
            if failure:
                self.respond(failure, {"error": "не удалось проверить блокчейн: fixture error"})
            else:
                proof = {"digest": digest, "status": status, "contract": "0x" + "1" * 40}
                if status == "registered":
                    proof.update(timestamp=1798588800, block=12345, txHash="0x" + "a" * 64, blockHash="0x" + "b" * 64)
                self.respond(200, proof)
        else:
            name = self.path.removeprefix("/proof/")
            if not name or name.startswith("p/"):
                name = "index.html"
            if name not in ("index.html", "app.js", "style.css", "favicon.svg"):
                self.respond(404, {})
                return
            content_type = {"index.html": "text/html; charset=utf-8", "app.js": "text/javascript",
                            "style.css": "text/css", "favicon.svg": "image/svg+xml"}[name]
            self.respond(200, (ROOT / "web" / name).read_bytes(), content_type)

    def do_POST(self):
        cls = type(self)
        raw = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        cls.requests.append(("POST", self.path, raw.decode()))
        assert raw == b"{}"
        assert self.headers["X-Proof-Request"] == "1"
        assert self.headers["Content-Type"] == "application/json"
        assert self.headers["Origin"] == f"http://127.0.0.1:{self.server.server_port}"
        if cls.send_failure:
            self.respond(502, {"error": "fixture uncertain send"})
        else:
            cls.status = "pending"
            cls.remaining -= 1
            self.respond(202, {"digest": self.path.rsplit("/", 1)[1], "status": "pending", "txHash": "0x" + "a" * 64})


def run():
    output = ROOT / "artifacts/ui"
    output.mkdir(parents=True, exist_ok=True)
    server = ThreadingHTTPServer(("127.0.0.1", 0), Fixture)
    thread = Thread(target=server.serve_forever, daemon=True)
    thread.start()
    base = f"http://127.0.0.1:{server.server_port}/proof/"
    checks = []
    with tempfile.TemporaryDirectory(prefix="proof-ui-", dir="/tmp/opencode", ignore_cleanup_errors=True) as profile:
        browser = subprocess.Popen([
            "google-chrome", "--headless", "--no-sandbox", "--disable-gpu",
            "--disable-background-networking", "--no-first-run",
            "--remote-debugging-address=127.0.0.1", "--remote-debugging-port=0",
            f"--user-data-dir={profile}", "about:blank",
        ], stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True, start_new_session=True)
        try:
            endpoint = next(line.split("DevTools listening on ", 1)[1].strip()
                            for line in browser.stderr if "DevTools listening on " in line)
            with urlopen(f"http://{urlparse(endpoint).netloc}/json/list", timeout=10) as r:
                pages = json.load(r)
            c = CDP(next(p["webSocketDebuggerUrl"] for p in pages if p["type"] == "page"))
            c.call("Runtime.enable")
            c.call("Network.enable")
            c.call("Page.enable")

            def navigate(suffix=""):
                c.call("Page.navigate", url=base + suffix)
                c.wait("typeof ready !== 'undefined' && ready && !busy")

            def choose(contents="sample", name="sample.txt"):
                c.js(f"selectFile(new File([{json.dumps(contents)}], {json.dumps(name)}))")
                c.wait("!busy")

            def check(condition, label):
                assert c.js(condition), label
                checks.append(label)

            c.call("Emulation.setDeviceMetricsOverride", width=1440, height=900, deviceScaleFactor=1, mobile=False)
            navigate()
            check("language === 'en' && document.documentElement.lang === 'en'", "English default")
            check("!$('technical').open && $('result').hidden && $('action').hidden && $('share').hidden", "One empty drop area, details collapsed")
            check("document.querySelectorAll('input[type=file]').length === 1 && !document.querySelector('[role=tablist]')", "Single scenario without tabs")
            c.screenshot(output / "01-empty-desktop.png")
            choose()
            expected = "0x" + hashlib.sha256(b"sample").hexdigest()
            check(f"digest === {json.dumps(expected)} && state === 'absent' && !$('action').disabled", "Automatic SHA-256 lookup and one-click offer")
            assert not any(r[0] == "POST" for r in Fixture.requests), "automatic write"
            c.screenshot(output / "02-absent.png")
            c.js("$('action').click(); $('action').click()")
            c.wait("!busy && state === 'pending'")
            assert sum(r[0] == "POST" for r in Fixture.requests) == 1, "double send"
            check("$('action').hidden && !$('refresh').hidden", "Pending registration cannot be resent")
            c.js("$('language').click()")
            check("state === 'pending' && $('proof-status').textContent === 'Регистрация выполняется'", "Language changes pending status")
            Fixture.status = "registered"
            c.js("$('refresh').click()")
            c.wait("!busy && state === 'registered'")
            check("!$('share').hidden && $('action').hidden", "Confirmed record offers copy link only")
            check("$('proof-time').textContent.includes('UTC') && $('registered-time').textContent.startsWith('Зарегистрирован:')", "Localized registration time")
            c.js("$('share').click()")
            c.wait("['copied','copyManual'].includes(note)")
            check(f"$('share-url').value.endsWith('/p/{expected}')", "Copy link or manual fallback")
            navigate("p/" + expected)
            check("language === 'ru' && state === 'linked' && digest === ''", "Persisted Russian and honest deep-link result before file check")
            choose()
            check("state === 'matched'", "Original file matches deep link")
            choose("changed")
            check("state === 'mismatch' && $('action').disabled && $('share').hidden", "Changed file rejected without registration")
            c.js("$('language').click()")
            check("$('proof-status').textContent === 'File does not match'", "Existing error translated immediately")
            navigate()
            check("language === 'en'", "English choice persisted")
            Fixture.status = "absent"
            Fixture.remaining = 0
            choose("quota")
            check("state === 'absent' && $('action').disabled && $('proof-description').textContent.includes('00:00 UTC')", "Exhausted shared quota blocks registration")
            Fixture.status = "registered"
            choose()
            check("state === 'registered' && !$('share').hidden", "Existing reads work after quota exhaustion")
            Fixture.remaining = 10
            Fixture.failure = 502
            choose("lookup failure")
            check("state === 'lookupError' && $('action').hidden && !$('refresh').hidden", "Read failure is not an absent record")
            check("!$('proof-description').textContent.match(/[а-я]/i) && $('error-detail').textContent.includes('fixture error')", "Localized error with raw diagnostic only in details")
            Fixture.failure = 429
            c.js("$('refresh').click()")
            c.wait("!busy")
            check("note === 'rate' && $('message').textContent.startsWith('Too many')", "Rate-limit error localized")
            Fixture.failure = 0
            Fixture.status = "absent"
            Fixture.send_failure = True
            choose("uncertain")
            c.js("$('action').click()")
            c.wait("!busy && state === 'sendError'")
            posts = sum(r[0] == "POST" for r in Fixture.requests)
            c.js("$('refresh').click()")
            c.wait("!busy && state === 'absent'")
            check("$('action').hidden && !$('refresh').hidden", "Ambiguous POST cannot be resent even after absent read")
            c.js("$('action').click()")
            assert sum(r[0] == "POST" for r in Fixture.requests) == posts
            Fixture.send_failure = False
            for status in ("uncertain", "reverted", "inconsistent", "unexpected"):
                Fixture.status = status
                choose(status)
                check("$('action').hidden && !$('refresh').hidden && $('share').hidden", f"Safe {status} state")
            Fixture.status = "pending"
            choose("paused")
            c.js("pollStarted = Date.now() - 301000; schedule(digest, epoch)")
            check("note === 'paused' && $('action').hidden", "Polling bounded to five minutes")
            c.js("selectFile({name:'large.bin',size:64*1024*1024+1})")
            check("state === 'tooLarge' && digest === '' && $('action').disabled", "64 MB file limit before reading")
            c.js("selectFile({name:'unreadable',size:1,arrayBuffer:async()=>{throw new Error('unreadable')}})")
            c.wait("!busy")
            check("state === 'readError' && $('action').hidden", "File read error is safe")
            Fixture.status = "registered"
            long_name = "<script>bad</script>" + "long-" * 50 + ".txt"
            choose("sample", long_name)
            check(f"$('file-title').textContent === {json.dumps(long_name)} && !$('file-title').querySelector('script')", "Filename rendered as text, not HTML")
            for width, height in ((390, 844), (320, 640), (768, 1024)):
                c.call("Emulation.setDeviceMetricsOverride", width=width, height=height, deviceScaleFactor=1, mobile=True)
                c.js("$('technical').open = true")
                check("document.documentElement.scrollWidth <= innerWidth", f"No overflow at {width}px with long filename and open details")
            choose()
            c.call("Emulation.setDeviceMetricsOverride", width=390, height=844, deviceScaleFactor=1, mobile=True)
            c.js("$('technical').open = false")
            c.screenshot(output / "03-mobile-en.png")
            c.js("$('language').click()")
            c.screenshot(output / "04-mobile-ru.png")
            # A slow old lookup must not replace the result for a newer file.
            Fixture.status = "absent"
            Fixture.held = "0x" + hashlib.sha256(b"slow").hexdigest()
            c.js("selectFile(new File(['slow'], 'slow.txt'))")
            assert Fixture.entered.wait(5), "slow lookup never entered"
            Fixture.status = "registered"
            choose("fast")
            Fixture.release.set()
            c.wait("!busy && state === 'registered'")
            # Wait for the held response, then ensure its stale absent result was discarded.
            c.wait("performance.getEntriesByType('resource').some(r => r.name.endsWith('/' + " + json.dumps(Fixture.held) + "))")
            check("digest !== " + json.dumps(Fixture.held) + " && state === 'registered'", "Stale asynchronous lookup ignored")
            # Actual drop event uses the same automatic path.
            c.js("""(()=>{const d=new DataTransfer(); d.items.add(new File(['drop'], 'dropped.txt'));
              $('dropzone').dispatchEvent(new DragEvent('drop',{dataTransfer:d,bubbles:true,cancelable:true}));})()""")
            c.wait("!busy && selectedFile?.name === 'dropped.txt'")
            check("state === 'registered'", "Drag and drop automatically checks the file")
            check("Object.keys(translations.en).sort().join() === Object.keys(translations.ru).sort().join()", "Complete matching translation dictionaries")
            check("[...document.querySelectorAll('[data-i18n]')].every(el => el.textContent === t(el.dataset.i18n))", "All static interface copy localized")
            requests = [e["params"]["request"] for e in c.events if e.get("method") == "Network.requestWillBeSent"]
            assert all(r["url"].startswith(base) for r in requests), "external browser request"
            assert all(not any(k.lower() == "authorization" for k in r["headers"]) for r in requests), "browser secret"
            assert all(r.get("postData") == "{}" for r in requests if r["method"] == "POST"), "file uploaded"
            errors = [e["params"] for e in c.events if e.get("method") == "Runtime.exceptionThrown"]
            assert not errors, errors
            checks.extend(["Only same-origin requests; no file or name upload", "No uncaught browser exceptions"])
            evidence = {"result": "PASS", "checks": checks, "fixtureRequests": len(Fixture.requests),
                        "fixturePosts": sum(r[0] == "POST" for r in Fixture.requests), "realTransactions": 0}
            (output / "evidence.json").write_text(json.dumps(evidence, indent=2) + "\n")
            print(json.dumps(evidence, indent=2))
        finally:
            Fixture.release.set()
            os.killpg(browser.pid, signal.SIGTERM)
            try:
                browser.wait(timeout=10)
            except subprocess.TimeoutExpired:
                os.killpg(browser.pid, signal.SIGKILL)
                browser.wait(timeout=5)
            server.shutdown()
            server.server_close()
            thread.join(timeout=5)


if __name__ == "__main__":
    run()
