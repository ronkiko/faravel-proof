package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

const testDigest = "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const testAddress = "0x1111111111111111111111111111111111111111"
const testHash = "0xbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

type fixture struct {
	app      *app
	sends    atomic.Int32
	included atomic.Bool
	reject   bool
	fault    atomic.Int32
}

func newFixture(t *testing.T, reject bool) *fixture {
	t.Helper()
	var art artifact
	if err := json.Unmarshal(contractJSON, &art); err != nil {
		t.Fatal(err)
	}
	parsed, err := abi.JSON(bytes.NewReader(art.ABI))
	if err != nil {
		t.Fatal(err)
	}
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	c := &chain{key: key, wallet: crypto.PubkeyToAddress(key.PublicKey), abi: parsed, runtime: common.FromHex(art.Runtime), code: common.FromHex(art.Bytecode)}
	f := &fixture{reject: reject}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string
			Params []json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		var result any
		switch req.Method {
		case "eth_chainId":
			result = "0x2715"
			if f.fault.Load() == 1 {
				result = "0x1"
			}
		case "eth_gasPrice":
			result = "0x0"
			if f.fault.Load() == 2 {
				result = "0x1"
			}
		case "eth_getTransactionCount":
			result = "0x0"
		case "eth_estimateGas":
			result = "0x10000"
		case "eth_getCode":
			result = hexBytes(c.runtime)
			if f.fault.Load() == 4 {
				result = "0x6000"
			}
		case "eth_getBlockByNumber":
			result = map[string]any{"baseFeePerGas": "0x0", "number": "0x2a", "hash": testHash, "timestamp": "0x6553f100", "transactions": []any{}}
			if f.included.Load() {
				input, _ := c.abi.Pack("register", common.HexToHash(testDigest))
				result = map[string]any{"baseFeePerGas": "0x0", "number": "0x2a", "hash": testHash, "timestamp": "0x6553f100", "transactions": []any{map[string]string{"hash": testHash, "from": c.wallet.Hex(), "to": testAddress, "input": hexBytes(input)}}}
			}
			if f.fault.Load() == 3 {
				result = map[string]any{"baseFeePerGas": "0x1"}
			}
		case "eth_call":
			var call map[string]string
			_ = json.Unmarshal(req.Params[0], &call)
			method, _ := c.abi.MethodById(common.FromHex(call["data"])[:4])
			var raw []byte
			if method.Name == "signer" {
				raw, _ = method.Outputs.Pack(c.wallet)
			} else {
				ts, bn := uint64(0), uint64(0)
				if f.included.Load() {
					ts, bn = 1700000000, 42
				}
				raw, _ = method.Outputs.Pack(ts, bn)
			}
			result = hexBytes(raw)
		case "eth_getTransactionReceipt":
			result = nil
		case "eth_sendRawTransaction":
			f.sends.Add(1)
			// The durable guard must exist before ANY network send.
			jraw, err := os.ReadFile(filepath.Join(f.app.c.DataDir, "journal.json"))
			if err != nil || !bytes.Contains(jraw, []byte("uncertain")) {
				t.Error("send preceded journal")
			}
			if f.reject {
				respond(w, 200, map[string]any{"jsonrpc": "2.0", "id": 1, "error": map[string]int{"code": -32000}})
				return
			}
			var encoded string
			_ = json.Unmarshal(req.Params[0], &encoded)
			var tx types.Transaction
			if err = tx.UnmarshalBinary(common.FromHex(encoded)); err != nil {
				t.Error(err)
			}
			result = tx.Hash().Hex()
		default:
			t.Errorf("unexpected RPC %s", req.Method)
		}
		respond(w, 200, map[string]any{"jsonrpc": "2.0", "id": 1, "result": result})
	}))
	t.Cleanup(server.Close)
	c.url, c.client = server.URL, server.Client()
	dir := t.TempDir()
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f.app = &app{c: config{Origin: "http://127.0.0.1:8095", DataDir: dir,
		DailyRegistrations: 1, ReadPerMinute: 30, WritePerMinute: 3,
		GlobalReadPerMinute: 90, GlobalWritePerMinute: 10}, chain: c,
		j:     &journal{Deployment: &attempt{Address: testAddress, Hash: testHash, Status: "confirmed"}, Records: map[string]*attempt{}},
		cache: map[string]cached{}, limits: map[string]*bucket{}}
	return f
}

func TestRegistrationConcurrentIdempotency(t *testing.T) {
	f := newFixture(t, false)
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, _, err := f.app.register(context.Background(), testDigest)
			if err != nil || p.Status != "pending" {
				t.Errorf("register: %+v %v", p, err)
			}
		}()
	}
	wg.Wait()
	if n := f.sends.Load(); n != 1 {
		t.Fatalf("sends=%d", n)
	}
	var stored journal
	raw, err := os.ReadFile(filepath.Join(f.app.c.DataDir, "journal.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	f.app.j = &stored // process restart, durable slot must still be occupied
	_, status, err := f.app.register(context.Background(), "0x"+strings.Repeat("c", 64))
	if err == nil || status != 429 || f.sends.Load() != 1 {
		t.Fatal("durable budget bypassed")
	}
}
func TestUncertainSendNeverRetried(t *testing.T) {
	f := newFixture(t, true)
	for range 3 {
		p, status, err := f.app.register(context.Background(), testDigest)
		if err != nil || p.Status != "uncertain" || status < 200 || status > 202 {
			t.Fatalf("%+v %d %v", p, status, err)
		}
	}
	if f.sends.Load() != 1 {
		t.Fatal("uncertain send retried")
	}
}
func TestLookupReadsChainNotJournal(t *testing.T) {
	f := newFixture(t, false)
	f.included.Store(true)
	p, err := f.app.chain.lookup(context.Background(), testAddress, testDigest)
	if err != nil || p.Status != "registered" || p.Block != 42 || p.Timestamp != 1700000000 || p.TxHash != testHash {
		t.Fatalf("%+v %v", p, err)
	}
	f.included.Store(false)
	p, err = f.app.chain.lookup(context.Background(), testAddress, testDigest)
	if err != nil || p.Status != "absent" {
		t.Fatalf("%+v %v", p, err)
	}
}
func TestPreparedTransactionIsClientSignedAndChainBound(t *testing.T) {
	f := newFixture(t, false)
	to := common.HexToAddress(testAddress)
	tx, err := f.app.chain.prepare(context.Background(), &to, []byte{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	sender, err := types.Sender(types.NewEIP155Signer(big.NewInt(chainID)), tx)
	if err != nil || sender != f.app.chain.wallet || tx.ChainId().Int64() != chainID || tx.GasPrice().Sign() != 0 || tx.Value().Sign() != 0 || tx.Nonce() != 0 || *tx.To() != to {
		t.Fatal("unsafe signed fields")
	}
	if f.sends.Load() != 0 {
		t.Fatal("prepare sent transaction")
	}
}
func request(h http.Handler, method, path, origin string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:8095"+path, strings.NewReader("{}"))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Proof-Request", "1")
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func TestPrefixRoutesAndCSRF(t *testing.T) {
	f := newFixture(t, false)
	h := f.app.handler()
	for _, path := range []string{"/proof/", "/proof/app.js", "/proof/style.css", "/proof/demo.txt", "/proof/favicon.svg", "/proof/p/" + testDigest, "/proof/api/config"} {
		w := request(h, "GET", path, "")
		if w.Code != 200 {
			t.Errorf("%s: %d", path, w.Code)
		}
		if w.Header().Get("Content-Security-Policy") == "" {
			t.Error("missing CSP")
		}
		if strings.Contains(w.Body.String(), f.app.chain.token) && f.app.chain.token != "" {
			t.Error("token exposed")
		}
	}
	for _, path := range []string{"/api/config", "/app.js", "/other/", "/proof/contracts/ProofRegistry.sol", "/proof/data/journal.json", "/proof/p/nope"} {
		if w := request(h, "GET", path, ""); w.Code != 404 {
			t.Errorf("unexpected route %s %d", path, w.Code)
		}
	}
	if w := request(h, "GET", "/proof", ""); w.Code != 303 || w.Header().Get("Location") != "/proof/" {
		t.Fatal("prefix redirect")
	}
	for _, origin := range []string{"", "https://evil.test", "http://127.0.0.1:8095.evil.test"} {
		if w := request(h, "POST", "/proof/api/proofs/"+testDigest, origin); w.Code != 403 {
			t.Fatalf("CSRF allowed: %s %d", origin, w.Code)
		}
	}
	if f.sends.Load() != 0 {
		t.Fatal("CSRF caused write")
	}
	r := httptest.NewRequest("GET", "http://evil.test/proof/api/config", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("host guard bypass")
	}
}
func TestMalformedDigestNeverReachesRPC(t *testing.T) {
	f := newFixture(t, false)
	for _, d := range []string{"hello", "0x" + strings.Repeat("0", 64), "0x" + strings.Repeat("g", 64)} {
		if w := request(f.app.handler(), "GET", "/proof/api/proofs/"+d, ""); w.Code != 400 {
			t.Errorf("invalid digest accepted %d", w.Code)
		}
	}
}
func TestRateLimitsBoundMemoryAndWrites(t *testing.T) {
	f := newFixture(t, false)
	for range 3 {
		if !f.app.allowed("ip", true) {
			t.Fatal("early rejection")
		}
	}
	if f.app.allowed("ip", true) {
		t.Fatal("write limit bypassed")
	}
	if !f.app.allowed("ip", false) {
		t.Fatal("reads unnecessarily disabled")
	}
	for i := 0; i < 100; i++ {
		f.app.allowed(fmt.Sprintf("other-%d", i), false)
	}
	if f.app.allowed("third", false) {
		t.Fatal("global limit bypass")
	}
	f.app.limits = map[string]*bucket{"ip": {since: time.Now().Add(-2 * time.Minute), reads: 30}}
	if !f.app.allowed("ip", false) {
		t.Fatal("window not expired")
	}
}
func TestJournalLockAndSecretPermissions(t *testing.T) {
	dir := t.TempDir()
	_ = os.Chmod(dir, 0700)
	j, lock, err := openJournal(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, other, err := openJournal(dir); err == nil {
		other.Close()
		t.Fatal("second writer allowed")
	}
	if err = atomicJSON(filepath.Join(dir, "journal.json"), j); err != nil {
		t.Fatal(err)
	}
	lock.Close()
	_, lock, err = openJournal(dir)
	if err != nil {
		t.Fatal(err)
	}
	lock.Close()
	path := filepath.Join(dir, "secret")
	_ = os.WriteFile(path, []byte("secret"), 0644)
	if _, err = protectedRead(path); err == nil {
		t.Fatal("public secret accepted")
	}
	_ = os.Chmod(path, 0600)
	_ = os.Symlink(path, path+".link")
	if _, err = protectedRead(path + ".link"); err == nil {
		t.Fatal("symlink accepted")
	}
}
func TestRPCBudgetDurableAndFailClosed(t *testing.T) {
	c := &chain{budgetPath: filepath.Join(t.TempDir(), "rpc-budget.json"), budgetDay: time.Now().UTC().Format("2006-01-02"), budgetUsed: 299, budgetLimit: 300}
	if err := c.consumeRPC(); err != nil {
		t.Fatal(err)
	}
	if err := c.consumeRPC(); err == nil {
		t.Fatal("daily ceiling bypassed")
	}
	var saved struct {
		Day  string
		Used int
	}
	raw, _ := os.ReadFile(c.budgetPath)
	_ = json.Unmarshal(raw, &saved)
	if saved.Used != 300 {
		t.Fatal("budget not persisted")
	}
	c = &chain{budgetPath: filepath.Join(t.TempDir(), "missing", "budget"), budgetLimit: 300}
	if c.consumeRPC() == nil || !c.budgetFrozen {
		t.Fatal("budget failure was open")
	}
}
func TestDeploymentCannotRepeat(t *testing.T) {
	f := newFixture(t, false)
	if f.app.deploy(context.Background()) == nil || f.sends.Load() != 0 {
		t.Fatal("repeated deployment attempted")
	}
}

func TestSafetyPreflightRejectsOtherChainFeesAndRuntime(t *testing.T) {
	f := newFixture(t, false)
	for _, fault := range []int32{1, 2, 3} {
		f.fault.Store(fault)
		if _, err := f.app.chain.prepare(context.Background(), nil, []byte{1}); err == nil {
			t.Errorf("unsafe preflight accepted %d", fault)
		}
	}
	f.fault.Store(4)
	if f.app.chain.checkContract(context.Background(), testAddress) == nil {
		t.Fatal("different runtime accepted")
	}
	if f.sends.Load() != 0 {
		t.Fatal("unsafe state caused a send")
	}
}

func TestFailedJournalPreventsSendAndFreezesWrites(t *testing.T) {
	f := newFixture(t, false)
	f.app.c.DataDir = filepath.Join(t.TempDir(), "does-not-exist")
	_, status, err := f.app.register(context.Background(), testDigest)
	if err == nil || status != 503 || !f.app.frozen || f.sends.Load() != 0 {
		t.Fatal("journal failure did not fail closed")
	}
}
