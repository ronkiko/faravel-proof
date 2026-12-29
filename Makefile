.PHONY: build test contract run
build:
	CGO_ENABLED=0 go build -buildvcs=false -trimpath -o faravel-proof .
test:
	go test -race ./...
contract:
	@mkdir -p artifacts
	solc --optimize --evm-version paris --combined-json abi,bin,bin-runtime contracts/ProofRegistry.sol > artifacts/compiled.json
	python3 scripts/artifact.py
run:
	go run .
