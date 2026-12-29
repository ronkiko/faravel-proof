# Public deployment candidate

Operator-authorized scope: independent repository and VPS2 deployment at
https://dapps.faravel.app/proof/, existing contract and signer, protected custody,
10 new registrations per UTC day. No Gateway restart or Blockchain site change.

## Local QA

- `go test -race ./...`: PASS (18 tests).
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
