"""Independent, bounded READ-ONLY public BaaS verification of the demo.
Never signs, deploys, sends, funds, replaces or retries transactions.
"""
import json
import os
from pathlib import Path
import stat
from urllib.request import Request, urlopen

ROOT = Path(__file__).resolve().parent.parent
TOKEN_PATH = Path(os.getenv("PROOF_TOKEN_FILE", "~/.config/faravel/faravel-proof-dev.token")).expanduser()
info = TOKEN_PATH.lstat()
if not stat.S_ISREG(info.st_mode) or info.st_mode & 0o077:
    raise SystemExit("API token file must be owner-only and not a symlink")
token = TOKEN_PATH.read_text().strip()
journal = json.loads((ROOT / "data/journal.json").read_text())
artifact = json.loads((ROOT / "contract.json").read_text())
saved = json.loads((ROOT / "artifacts/acceptance/live-browser-evidence.json").read_text())
proof = saved["proof"]
calls = []
ALLOWED = {"eth_chainId", "eth_getCode", "eth_getTransactionReceipt",
           "eth_getTransactionByHash", "eth_getBlockByNumber",
           "eth_getTransactionCount", "eth_estimateGas"}


def rpc(method, params, expect_error=False):
    assert method in ALLOWED
    calls.append(method)
    request = Request(
        "https://blockchain.faravel.app/rpc",
        data=json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params}).encode(),
        headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"},
    )
    with urlopen(request, timeout=20) as response:
        result = json.load(response)
    if expect_error:
        assert "error" in result, "contract failed to reject prohibited call"
        return result["error"]["code"]
    assert "error" not in result, "public BaaS returned an error"
    return result["result"]


assert rpc("eth_chainId", []) == "0x2715"
assert rpc("eth_getCode", [proof["contract"], "latest"]).lower() == "0x" + artifact["runtime"].lower()
receipts = []
for tx_hash in [journal["deployment"]["hash"], proof["txHash"]]:
    receipt = rpc("eth_getTransactionReceipt", [tx_hash])
    assert receipt and receipt["status"] == "0x1"
    assert receipt["transactionHash"].lower() == tx_hash.lower()
    assert int(receipt["effectiveGasPrice"], 16) == 0
    receipts.append({k: receipt[k] for k in ["transactionHash", "blockNumber", "blockHash", "status", "gasUsed", "effectiveGasPrice"]})
assert receipts[1]["blockHash"] == proof["blockHash"]
assert int(receipts[1]["blockNumber"], 16) == proof["block"]
tx = rpc("eth_getTransactionByHash", [proof["txHash"]])
assert tx["to"].lower() == proof["contract"].lower()
assert tx["input"][10:].lower() == proof["digest"][2:].lower()
assert int(tx["value"], 16) == int(tx["gasPrice"], 16) == 0
assert int(tx["nonce"], 16) == 1
assert int(tx["chainId"], 16) == 10005
assert int(rpc("eth_getTransactionCount", [tx["from"], "latest"]), 16) == 2
block = rpc("eth_getBlockByNumber", [hex(proof["block"]), False])
assert block["hash"] == proof["blockHash"]
assert int(block["timestamp"], 16) == proof["timestamp"]
assert proof["txHash"] in block["transactions"]
duplicate_error = rpc("eth_estimateGas", [{
    "from": tx["from"], "to": tx["to"], "data": tx["input"], "gasPrice": "0x0"
}], expect_error=True)
unauthorized_error = rpc("eth_estimateGas", [{
    "from": "0x0000000000000000000000000000000000000001",
    "to": tx["to"], "data": tx["input"], "gasPrice": "0x0"
}], expect_error=True)
evidence = {
    "result": "PASS", "endpoint": "https://blockchain.faravel.app/rpc",
    "chain": 10005, "contract": proof["contract"], "wallet": tx["from"],
    "walletLatestNonce": 2, "receipts": receipts,
    "canonicalBlockAndTimestampMatch": True, "runtimeMatchesArtifact": True,
    "duplicateEstimateRejected": duplicate_error,
    "unauthorizedEstimateRejected": unauthorized_error,
    "readOnlyRPCCalls": calls, "sendAttempts": 0,
}
(ROOT / "artifacts/acceptance/public-readback.json").write_text(json.dumps(evidence, indent=2) + "\n")
print(json.dumps(evidence, indent=2))
