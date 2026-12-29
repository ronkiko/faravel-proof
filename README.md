# Faravel Proof

Independent Go + HTML/CSS/JS DApp using Faravel's ordinary public BaaS API.
Files and filenames stay in the browser; only SHA-256 digests are submitted.

**Public app:** https://dapps.faravel.app/proof/

Existing contract on Alpha chain **10005**:
`0x73bcD2ba26da17107159215Cbcf6C15A391aEaD6`.
Signer: `0x5eb6e211d9d2d98c66f71e8308febbc4d3becdab`.
The backend verifies deployment receipt, exact runtime, signer, chain ID and
zero fees before serving. Startup never deploys a contract or generates keys.

## Build and test

Go 1.26, pinned dependencies in `go.mod` / `go.sum`:

```sh
make build test
go vet ./...
node --check web/app.js
python3 scripts/ui_check.py
```

The UI check uses installed Chromium and Python's standard library, with a
localhost-only API fixture. It never accesses custody, the real chain or a live
writer. Screenshots and machine evidence go into ignored `artifacts/ui/`.

## Interface

One file area automatically checks the fingerprint. Existing records offer a
copyable link; absent records offer one explicit registration button. There
are no separate checking/registration modes. Files remain local (64 MiB max).
Technical data and detailed limitations are collapsed by default; the Alpha
reset warning remains visible.

English is the default. The compact EN/RU control translates the whole UI,
including active results, errors and dates, and persists only the language in
browser local storage. The app still works if storage is unavailable.
Share links preserve the original-file comparison: a record found from a link
is not presented as a matching file until the selected file matches.
Pending/uncertain registration is never automatically resent.

Solidity compilation is not needed to build the app; the ABI and bytecode
are embedded in `contract.json`. The original compiler is solc 0.8.35
(optimizer, EVM Paris). `make contract` rebuilds the artifact, not the live
contract. Original local evidence: [ACCEPTANCE.md](ACCEPTANCE.md).

## Quotas

All limits are operator-controlled environment settings; changes require
restarting **only `faravel-proof.service`**:

| Setting | Default | Meaning |
|---|---:|---|
| `PROOF_DAILY_REGISTRATIONS` | 10 | Global new registration attempts / UTC day |
| `PROOF_RPC_DAILY_LIMIT` | 1000 | Global BaaS calls / UTC day, including failures |
| `PROOF_READ_PER_MINUTE` | 30 | API requests / visitor IP / minute |
| `PROOF_WRITE_PER_MINUTE` | 3 | POST requests / visitor IP / minute |
| `PROOF_GLOBAL_READ_PER_MINUTE` | 90 | All API requests / minute |
| `PROOF_GLOBAL_WRITE_PER_MINUTE` | 10 | All POST requests / minute |

Zero disables the corresponding allowance. Invalid limits fail startup.
UTC days reset at 00:00 UTC, not a rolling 24-hour window.
An attempt occupies a slot durably **before** sending; reverted/uncertain
attempts still count. GET checks and duplicate POSTs for existing proofs
do **not** consume registration slots. The original historical demo proof
has no daily timestamp and does not consume the public daily allowance.

The application-wide BaaS ceiling and minute limits separately protect reads
and the shared RPC account; reads are not unlimited. A visitor rotating IPs
cannot bypass the global registration limit. There is no CAPTCHA or identity
requirement: a determined visitor can exhaust the ten public slots.
Local budgets cannot guarantee remaining allowance on the shared BaaS account.

## Deployment isolation

See [deployment procedure](deploy/README.md). The independent vhost
`dapps.faravel.app` proxies only `/proof/` to loopback port 8095.
No changes to the Blockchain site's vhost, releases, Gateway configuration,
keys, permissions or process are required.

- Dedicated unprivileged `faravel-proof` system user and hardened systemd unit.
- Wallet and bearer: root-only `/etc/faravel-proof/`, delivered to the service
  by `LoadCredential`, never source control, argv, browser, URLs or logs.
- Journal and RPC counter: `/var/lib/faravel-proof/`, 0700 directory / 0600 files.
- Only one active backend may use the wallet. Do not run the old local instance
  while the public service is active.
- Preserve the journal, wallet and counter together; never clear them to retry
  a transaction or bypass limits. No automatic send retry, replacement or redeploy.
- Atomic fsync-before-send and file locking protect against concurrent writes.
- Exact Host, Origin, JSON header, body size, CSP, rate limits and bounded cache.
- `PROOF_TRUST_LOOPBACK_PROXY=true` accepts Nginx's overwritten `X-Real-IP`
  only for loopback peers. Backend must never listen on a public address.
- App health: `/proof/health/live`, `/proof/health/ready`; these are local
  process/journal checks, not a fresh chain availability guarantee.

## API

| Method | Path | Purpose |
|---|---|---|
| GET | `/proof/api/config` | Contract and remaining daily registrations |
| GET | `/proof/api/proofs/0x<64 hex>` | Read proof from contract/canonical block |
| POST | `/proof/api/proofs/0x<64 hex>` | Idempotent registration; body `{}` |

POST requires matching `Origin`, `Content-Type: application/json` and
`X-Proof-Request: 1`. Digest-specific share URLs: `/proof/p/0x<64 hex>`.
Files are limited to 64 MiB in the browser.

This is an Alpha test-chain service, not proof of authorship, legal notarization
or an independently trusted timestamp. Chain history can be reset.
