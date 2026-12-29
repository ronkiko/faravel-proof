"""Bounded Chromium acceptance via CDP. Python standard library only.

Default: read-only existing proof checks.
--register: ONE explicitly authorized click for an absent digest. Never retries.
No credentials are read by this script or given to Chromium.
"""
import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import socket
import signal
import struct
import subprocess
import tempfile
from urllib.parse import urlparse
from urllib.request import urlopen

ROOT = Path(__file__).resolve().parent.parent


class CDP:
    def __init__(self, url):
        u = urlparse(url)
        self.sock = socket.create_connection((u.hostname, u.port), timeout=350)
        key = base64.b64encode(os.urandom(16)).decode()
        self.sock.sendall((
            f"GET {u.path} HTTP/1.1\r\nHost: {u.netloc}\r\n"
            f"Upgrade: websocket\r\nConnection: Upgrade\r\n"
            f"Sec-WebSocket-Key: {key}\r\nSec-WebSocket-Version: 13\r\n\r\n"
        ).encode())
        response = b""
        while not response.endswith(b"\r\n\r\n"):
            response += self.sock.recv(1)
        assert b" 101 " in response, response
        self.seq = 0
        self.events = []

    def read(self, length):
        out = b""
        while len(out) < length:
            chunk = self.sock.recv(length - len(out))
            if not chunk:
                raise RuntimeError("CDP disconnected")
            out += chunk
        return out

    def send(self, payload, opcode=1):
        mask = os.urandom(4)
        n = len(payload)
        header = bytes([0x80 | opcode, 0x80 | min(n, 126)])
        if n >= 65536:
            header = bytes([0x80 | opcode, 0x80 | 127]) + struct.pack(">Q", n)
        elif n >= 126:
            header += struct.pack(">H", n)
        self.sock.sendall(header + mask + bytes(v ^ mask[i % 4] for i, v in enumerate(payload)))

    def receive(self):
        result = b""
        while True:
            first, second = self.read(2)
            n = second & 127
            if n == 126:
                n = struct.unpack(">H", self.read(2))[0]
            elif n == 127:
                n = struct.unpack(">Q", self.read(8))[0]
            mask = self.read(4) if second & 128 else None
            payload = self.read(n)
            if mask:
                payload = bytes(v ^ mask[i % 4] for i, v in enumerate(payload))
            opcode = first & 15
            if opcode == 9:
                self.send(payload, 10)
                continue
            if opcode == 8:
                raise RuntimeError("CDP closed")
            result += payload
            if first & 128:
                return json.loads(result)

    def call(self, method, **params):
        self.seq += 1
        seq = self.seq
        self.send(json.dumps({"id": seq, "method": method, "params": params}).encode())
        while True:
            message = self.receive()
            if message.get("id") == seq:
                if "error" in message:
                    raise RuntimeError(message["error"])
                return message.get("result", {})
            self.events.append(message)

    def js(self, expression):
        result = self.call("Runtime.evaluate", expression=expression,
                           returnByValue=True, awaitPromise=True, userGesture=True)
        if result.get("exceptionDetails"):
            raise RuntimeError(result["exceptionDetails"])
        return result["result"].get("value")

    def wait(self, expression, milliseconds=15000):
        return self.js(f"""(async()=>{{
          const end=Date.now()+{milliseconds};
          while(Date.now()<end){{
            if ({expression}) return true;
            await new Promise(resolve=>setTimeout(resolve,100));
          }}
          throw new Error("Timed out waiting for UI condition");
        }})()""")

    def file(self, path):
        root = self.call("DOM.getDocument")["root"]["nodeId"]
        node = self.call("DOM.querySelector", nodeId=root, selector="#file")["nodeId"]
        self.call("DOM.setFileInputFiles", nodeId=node, files=[str(path)])

    def screenshot(self, path):
        result = self.call("Page.captureScreenshot", captureBeyondViewport=True)
        path.write_bytes(base64.b64decode(result["data"]))


def run(register, base, output, selected_file):
    base = base.rstrip("/")
    output.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="proof-chrome-", dir="/tmp/opencode", ignore_cleanup_errors=True) as profile:
        browser = subprocess.Popen([
            "google-chrome", "--headless", "--no-sandbox", "--disable-gpu",
            "--disable-background-networking", "--no-first-run",
            "--remote-debugging-address=127.0.0.1", "--remote-debugging-port=0",
            f"--user-data-dir={profile}", "about:blank",
        ], stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True, start_new_session=True)
        try:
            endpoint = None
            for line in browser.stderr:
                if "DevTools listening on " in line:
                    endpoint = line.split("DevTools listening on ", 1)[1].strip()
                    break
            if endpoint is None:
                raise RuntimeError("Chromium did not start")
            u = urlparse(endpoint)
            with urlopen(f"http://{u.netloc}/json/list", timeout=10) as response:
                pages = json.load(response)
            c = CDP(next(p["webSocketDebuggerUrl"] for p in pages if p["type"] == "page"))
            c.call("Network.enable")
            c.call("Runtime.enable")
            c.call("Page.enable")
            c.call("Emulation.setDeviceMetricsOverride", width=1440, height=1150, deviceScaleFactor=1, mobile=False)
            c.call("Page.navigate", url=base + "/")
            c.wait("typeof ready !== 'undefined' && ready && !busy")
            assert c.js("document.documentElement.lang") == "en", "English is not the default"
            initial_remaining = c.js("remaining")
            c.screenshot(output / "01-desktop.png")
            assert c.js("document.documentElement.scrollWidth <= innerWidth"), "desktop overflow"
            digest = "0x" + hashlib.sha256(selected_file.read_bytes()).hexdigest()
            c.file(selected_file)
            c.wait(f"digest === {json.dumps(digest)} && !busy && lastProof !== null")
            assert c.js("digest") == digest, "browser/server SHA-256 mismatch"
            if register:
                assert c.js("remaining > 0 && lastProof.status === 'absent'"), "refusing repeated live registration"
                initial_remaining = c.js("remaining")
                c.js("document.getElementById('action').click()")
                c.wait("lastProof && ['pending','uncertain','registered'].includes(lastProof.status)")
                c.screenshot(output / "02-pending.png")
                c.wait("lastProof && lastProof.status === 'registered'", 270000)
            else:
                assert c.js("lastProof.status === 'registered'"), "test fingerprint is not registered"
            evidence = {"result": "PASS", "digest": digest, "proof": c.js("lastProof"), "registeredThisRun": register}
            c.screenshot(output / "03-registered.png")
            # Only explicitly authorized registration runs exercise duplicate POST.
            if register:
                duplicate = c.js(f"""(async()=>{{
                  const r=await fetch('/proof/api/proofs/{digest}',{{method:'POST',
                    headers:{{'Content-Type':'application/json','X-Proof-Request':'1'}},body:'{{}}'}});
                  return {{status:r.status,proof:await r.json()}};
                }})()""")
                assert duplicate["status"] == 200 and duplicate["proof"]["txHash"] == evidence["proof"]["txHash"], duplicate
            budget = c.js("(async()=>await (await fetch('/proof/api/config')).json())()")
            if register:
                assert budget["remaining"] == initial_remaining - 1, budget
            else:
                assert budget["remaining"] == initial_remaining, budget
            evidence["remainingAfterReadAndDuplicate"] = budget["remaining"]
            evidence["dailyLimit"] = budget["dailyLimit"]
            c.js("document.getElementById('share').click()")
            c.wait("['copied','copyManual'].includes(note)")
            link = c.js("document.getElementById('share-url').value")
            assert link == f"{base}/p/{digest}", link
            evidence["shareLink"] = link
            c.call("Page.navigate", url=link)
            c.wait("typeof ready !== 'undefined' && ready && !busy && lastProof?.status === 'registered'")
            c.file(selected_file)
            c.wait("digest === target && !busy")
            assert c.js("state") == "matched"
            c.js("selectFile(new File(['different bytes'], 'changed.txt'))")
            c.wait("state === 'mismatch'")
            assert c.js("document.getElementById('action').disabled"), "mismatch registration enabled"
            evidence["mismatchRejected"] = True
            c.screenshot(output / "04-mismatch.png")
            c.js("document.getElementById('language').click()")
            assert c.js("document.documentElement.lang") == "ru"
            assert c.js("document.getElementById('proof-status').textContent") == "Файл не совпадает"
            c.call("Page.navigate", url=link)
            c.wait("typeof ready !== 'undefined' && ready && !busy && lastProof?.status === 'registered'")
            assert c.js("document.documentElement.lang") == "ru", "language not persisted"
            c.file(selected_file)
            c.wait("state === 'matched' && !busy")
            evidence["languageSwitchAndPersistence"] = True
            c.call("Emulation.setDeviceMetricsOverride", width=390, height=844, deviceScaleFactor=1, mobile=True)
            c.screenshot(output / "05-mobile.png")
            assert c.js("document.documentElement.scrollWidth <= innerWidth"), "mobile overflow"
            evidence["desktopAndMobileNoOverflow"] = True
            c.js("document.getElementById('technical').open = true")
            assert c.js("document.documentElement.scrollWidth <= innerWidth"), "technical details overflow"
            requests = [e["params"]["request"] for e in c.events if e.get("method") == "Network.requestWillBeSent"]
            for r in requests:
                assert r["url"].startswith(base + "/"), r["url"]
                assert not any(k.lower() == "authorization" for k in r["headers"]), "browser has API token"
                if r["method"] == "POST":
                    assert r.get("postData") == "{}", "file content/name leaked"
            errors = [e["params"] for e in c.events if e.get("method") == "Runtime.exceptionThrown"]
            assert not errors, errors
            evidence["browserRequests"] = [{"method": r["method"], "url": r["url"], "postData": r.get("postData")} for r in requests]
            evidence["noBrowserSecretsOrFileUpload"] = True
            evidence["uncaughtBrowserErrors"] = len(errors)
            (output / "browser-evidence.json").write_text(json.dumps(evidence, ensure_ascii=False, indent=2) + "\n")
            print(json.dumps(evidence, ensure_ascii=False, indent=2), flush=True)
        finally:
            try:
                os.killpg(browser.pid, signal.SIGTERM)
            except ProcessLookupError:
                pass
            try:
                browser.wait(timeout=10)
            except subprocess.TimeoutExpired:
                os.killpg(browser.pid, signal.SIGKILL)
                browser.wait(timeout=5)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--register", action="store_true", help="one explicitly authorized browser registration")
    parser.add_argument("--base-url", default="http://127.0.0.1:8095/proof")
    parser.add_argument("--output-dir", type=Path, default=ROOT / "artifacts/acceptance")
    parser.add_argument("--file", type=Path, default=ROOT / "web/demo.txt")
    args = parser.parse_args()
    run(args.register, args.base_url, args.output_dir, args.file.resolve())
