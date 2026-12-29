# Public deployment — PASS

**Acceptance URL:** https://dapps.faravel.app/proof/

**Source:** https://github.com/ronkiko/faravel-proof (branch `rc3`).
Deployment is complete; Director acceptance remains a separate action.

Operator-authorized scope: independent repository and VPS2 deployment at
https://dapps.faravel.app/proof/, existing contract and signer, protected custody,
10 new registrations per UTC day. No Gateway restart or Blockchain site change.

## Local QA

- `go test -race ./...`: PASS (18 tests).
- `go test ./...` with CGO disabled: PASS (same production signing implementation).
- `go vet ./...`: PASS.
- `node --check web/app.js`: PASS.
- Isolated actual Nginx routing/syntax check: PASS; unrelated routes not forwarded.
- Static Linux binary build (`CGO_ENABLED=0`): PASS.
- Added focused coverage: concurrent ten-slot ceiling, durable reload,
  UTC rollover, legacy journal retention, uncertain attempts consuming slots,
  checks/idempotent requests after exhaustion, zero/invalid config and proxy trust.

The static build added the pinned indirect pure-Go secp256k1 dependency to
`go.mod`. Full `go mod tidy` was stopped after slow downloads of unused
upstream test/optional dependencies; the actual static build and affected tests
pass. No live deployment/registration PASS is claimed by this candidate section.

## Safety

Gateway preflight: active PID 70053, NRestarts 0, both health endpoints 200.
Existing Public generation 9944c4828c026d89. Pre-deployment resources:
764 MiB RAM total, 495 MiB available; 9.9 GiB disk available.

Deployment must use the reviewed [owned-object procedure](deploy/README.md).
Original local demo evidence in ACCEPTANCE.md remains historical and does not
describe the public daily quota.

## Actual deployment evidence

- Exact application source `76dbd75` (full commit in installed `source.json`);
  static binary SHA-256:
  `1b0088836b42ec0d5c78f5d984817f47ab863d16cfe1fcdf53c17f30d964b831`.
- Independent `faravel-proof.service` enabled/active, dedicated unprivileged
  account, backend bound only to `127.0.0.1:8095`.
- New independent Nginx vhost and Let's Encrypt certificate for
  `dapps.faravel.app`, valid through **2027-03-29**. Existing renewal timer
  enabled; retained webroot challenge route and lineage-scoped deploy hook.
- Two graceful Nginx reloads, no Nginx or Gateway restart. An immediate TLS
  probe raced asynchronous reload completion and briefly saw the old default
  certificate; subsequent independent public HTTPS/browser checks passed.
  No certificate-verification bypass was used.
- Wallet and bearer stored root-only (0700 directory / 0600 files), exposed
  read-only to the dedicated service through systemd credentials. Journal and
  RPC budget are 0600 in the service-owned 0700 state directory.
- Original local writer stopped before custody transfer. Existing deployment
  and proof history retained. No new contract, wallet, funding or key rotation.
  Temporary uploaded secret copies removed. A verified 0600 off-host custody
  and state archive is retained in protected operator storage, outside Git.

### Browser and real transaction

Actual Chromium desktop 1440 px and mobile 390 px: PASS, no overflow or
uncaught JS exceptions. HTTPS assets, deep links, local SHA-256, matching and
changed-file checks, sharing, same-origin requests and no browser secrets/file
upload: PASS.

1. Existing demo proof read and duplicate POST: daily allowance stayed **10**.
2. Exactly **one** new fingerprint registered through an actual browser click:
   `0x169d0132b1536c825b2289530f471465efb13ce6578850dc9ef86ed5135bd2e0`.
3. Transaction:
   `0xe8f7254e6b836c3293d46f0200fbe84b20f3cca32a37de633b64cfbfbb92e694`.
   Canonical block **10356**, hash
   `0x72e2d4fc6e216fe7780d41e98bc816cd01fb7ba3b57b6d101e9f2f90b53b4507`.
4. Independent ordinary public BaaS receipt/transaction readback:
   `status=0x1`, `effectiveGasPrice=0x0`, `gasUsed=0xbc5b`,
   signer/contract/chain/calldata match; nonce **2**, no resend.
5. New-registration allowance **10 → 9**; subsequent reads, share-link checks
   and duplicate POST kept it at **9**. It resets at 00:00 UTC.

### VPS2 and existing Gateway

- **60/60** continuous authenticated public RPC `eth_chainId` requests
  succeeded across installation, both Nginx reloads and live browser registration.
  **0** observed failures (five-second sampling, not a claim of zero unobserved
  sub-second gaps).
- Gateway PID **70053**, original start timestamp and `NRestarts=0` unchanged.
  Existing `/health/live` and `/health/ready`: **200 / 200**.
- All **43** snapshotted existing site/config/unit file hashes unchanged;
  served Blockchain homepage hash unchanged. Public generation remains
  `9944c4828c026d89`.
- After verification: **477 MiB available RAM**, **9.9 GiB available disk**;
  load average `0.00, 0.02, 0.00`. Proof cgroup memory about **12.5 MiB**,
  observed peak **14.5 MiB**, four tasks, about **0.24 CPU-seconds** total.
  Hard limits: **128 MiB RAM**, **25% of one CPU**, no service swap.

Machine evidence/screenshots remain under ignored `artifacts/deployment/`:
`browser-existing/`, `browser-new/`, `independent-receipt.json`,
`rpc-continuity.json`, `host-before.json`, `host-after.json`.

Next action: Director opens the public URL for acceptance. No further live
operation is required for this deployment.

## Minimal interface update — ACTIVE, local and live QA PASS

Operator-approved scope: replace only the embedded Proof frontend and update
only `faravel-proof.service`. Keep contract, Go backend, custody, journal,
quotas, Gateway, Nginx and all other services unchanged.

- One file/drop area, automatic lookup, explicit registration only for a
  successfully checked absent fingerprint, copy link for a confirmed record.
- English default and complete Russian localization; saved language choice,
  immediate retranslation of active results/errors/dates. Technical data is
  collapsed; the Alpha reset warning remains visible.
- No new runtime dependencies, fonts, external requests or build toolchain.
- Local Chromium fixture: **37 checks PASS**, including drag/drop, deep links,
  matching/changed files, copy fallback, localization/persistence, quota
  exhaustion, read/send failures, duplicate-click prevention, uncertain-send
  safety, polling deadline, stale asynchronous results, hostile/long filenames,
  and 320/390/768 px layouts. **No real transactions**.
- `go test -race ./...`, `CGO_ENABLED=0 go vet -trimpath ./...`,
  `node --check web/app.js`, static Linux build and diff whitespace check PASS.
  Used an isolated writable Go cache because the default cache had inaccessible
  entries; serialized the static build after concurrent builds exhausted the
  local disk. No unrelated cache/data was removed.
- VPS2 preflight: Proof healthy, previous binary
  `1b0088836b42ec0d5c78f5d984817f47ab863d16cfe1fcdf53c17f30d964b831`;
  Gateway PID **70053**, NRestarts **0**, both health endpoints **200**.
  Captured **43** existing site/config/unit hashes and served homepage hash.
  Pinned Controller Host access authenticated the current VPS2 endpoint;
  no default SSH key or trust changes.

### Actual activation and verification

- Separate operator confirmation authorized VPS2's bounded Proof-only update.
  Published source `36239873dff4f16c0742d5ed7bf58f7e799a219b`; installed new
  immutable binary generation
  `bd1d2a7ecc9c6660371788432315a18e064d8e29603db24e12dce42d5a73ae56`.
  Uploaded bytes and installed `source.json` verify exactly.
- Atomically switched `/opt/faravel-proof/current` and restarted **only**
  `faravel-proof.service`. Active PID **72031**, NRestarts **0**; both local
  health endpoints **200**. No Nginx reload or other service restart.
- Existing wallet, bearer, journal, quota configuration, Proof unit and both
  Proof Nginx configs retained their exact hashes, owners, groups and modes.
  Runtime custody and limits were not replaced. The old immutable generation
  is retained as the daily-quota-compatible rollback target, using current
  state; no data restoration/reset is needed.
- Actual public Chromium desktop/mobile PASS: English default, automatic
  existing-file lookup, copy link, deep-link read and original-file comparison,
  rejection of a different file, Russian switch and persistence after
  navigation, collapsed/open details without overflow, no uncaught errors,
  no file/name upload or browser secrets. Public HTML/JS/CSS are byte-identical
  to the locally verified source.
- Live verification used **GET only**: no real POST, signing or new registration.
  Shared allowance stayed **8 → 8** during browser verification. Registration,
  pending/error branches and double-click protection were exercised only
  against the local fixture.
- Continuous authenticated public `eth_chainId`: **20/20 successful** sampled
  requests across activation and browser checks, **0 observed failures**
  (five-second sampling, not a claim about unobserved sub-second intervals).
- Gateway PID **70053**, original start time and NRestarts **0** unchanged;
  both Gateway health endpoints **200**. All **43** existing site/config/unit
  hashes and served Blockchain homepage hash unchanged.
- Proof memory **12,234,752 bytes**, observed peak **12,890,112 bytes**.
  VPS2 available memory **472 MiB**, disk **9.9 GiB** after verification.

Ignored machine evidence and screenshots: `artifacts/ui/` (local fixture) and
`artifacts/ui-deployment/` (preflight, activation, public assets, browser,
continuous RPC and before/after host snapshots). No application files or
credentials from these directories are committed.

Next — Director: review https://dapps.faravel.app/proof/ for acceptance.
No further live action is needed.
