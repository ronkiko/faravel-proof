"""Run over approved SSH on VPS2. Read-only, outputs no credential contents."""
import hashlib
import json
from pathlib import Path
import subprocess
from urllib.request import urlopen

def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()

config_path = Path("/etc/faravel-blockchain-api/config.json")
config = json.loads(config_path.read_text())
paths = [config_path, Path("/etc/nginx/conf.d/faravel-user-node-blockchain.conf"),
         Path("/usr/lib/systemd/system/faravel-blockchain-api.service")]
paths += sorted(Path("/etc/systemd/system/faravel-blockchain-api.service.d").glob("*"))
web = Path(config["web_root"])
paths += sorted(p for p in web.rglob("*") if p.is_file())
snapshot = {
    "gateway": subprocess.check_output(
        ["systemctl", "show", "faravel-blockchain-api", "-p", "MainPID",
         "-p", "ExecMainStartTimestamp", "-p", "NRestarts"], text=True).strip(),
    "hashes": {str(p): digest(p) for p in paths},
    "health": {},
}
for name in ("live", "ready"):
    with urlopen(f"http://127.0.0.1:18080/health/{name}", timeout=10) as r:
        snapshot["health"][name] = r.status
with urlopen("https://blockchain.faravel.app/", timeout=15) as r:
    snapshot["homepage"] = {"http": r.status, "sha256": hashlib.sha256(r.read()).hexdigest()}
snapshot["resources"] = {
    "memory": subprocess.check_output(["free", "-m"], text=True),
    "disk": subprocess.check_output(["df", "-h", "/"], text=True),
    "uptime": subprocess.check_output(["uptime"], text=True),
}
print(json.dumps(snapshot, indent=2))
