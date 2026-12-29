"""Normalize solc output; no npm or runtime compiler dependency."""
import json
from pathlib import Path

root = Path(__file__).resolve().parent.parent
compiled = json.loads((root / "artifacts/compiled.json").read_text())
contract = compiled["contracts"]["contracts/ProofRegistry.sol:ProofRegistry"]
(root / "contract.json").write_text(json.dumps({
    "compiler": compiled["version"],
    "evmVersion": "paris",
    "optimizer": True,
    "abi": contract["abi"],
    "bytecode": contract["bin"],
    "runtime": contract["bin-runtime"],
}, indent=2) + "\n")
