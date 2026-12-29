"""Bounded continuous ordinary RPC monitor; no writes and no secret output."""
import argparse
import json
from pathlib import Path
import time
from urllib.request import Request, urlopen

p = argparse.ArgumentParser()
p.add_argument("--token-file", type=Path, required=True)
p.add_argument("--output", type=Path, required=True)
p.add_argument("--stop-file", type=Path, required=True)
p.add_argument("--seconds", type=int, default=600)
args = p.parse_args()
if args.token_file.stat().st_mode & 0o077:
    raise SystemExit("token must be owner-only")
token = args.token_file.read_text().strip()
results = []
deadline = time.monotonic() + args.seconds
while time.monotonic() < deadline:
    start = time.monotonic()
    item = {"time": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())}
    try:
        request = Request("https://blockchain.faravel.app/rpc",
                          data=b'{"jsonrpc":"2.0","id":1,"method":"eth_chainId","params":[]}',
                          headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"})
        with urlopen(request, timeout=8) as response:
            body = json.load(response)
            item["http"] = response.status
        item["ok"] = body.get("result") == "0x2715" and "error" not in body
    except Exception as exc:
        item.update(ok=False, error=type(exc).__name__)
    item["ms"] = round((time.monotonic() - start) * 1000)
    results.append(item)
    args.output.write_text(json.dumps({"samples": results}, indent=2) + "\n")
    if args.stop_file.exists():
        break
    time.sleep(5)
summary = {"requests": len(results), "success": sum(r["ok"] for r in results),
           "failures": sum(not r["ok"] for r in results), "samples": results}
args.output.write_text(json.dumps(summary, indent=2) + "\n")
print(json.dumps({k: v for k, v in summary.items() if k != "samples"}))
raise SystemExit(0 if results and all(r["ok"] for r in results) else 1)
