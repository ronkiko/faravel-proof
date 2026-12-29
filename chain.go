package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

//go:embed contract.json
var contractJSON []byte

const chainID = 10005

type artifact struct {
	ABI      json.RawMessage `json:"abi"`
	Bytecode string          `json:"bytecode"`
	Runtime  string          `json:"runtime"`
}

type chain struct {
	url, token    string
	key           *ecdsa.PrivateKey
	wallet        common.Address
	abi           abi.ABI
	code, runtime []byte
	client        *http.Client
	budgetMu      sync.Mutex
	budgetPath    string
	budgetDay     string
	budgetUsed    int
	budgetLimit   int
	budgetFrozen  bool
}

func newChain(c config) (*chain, error) {
	token, err := protectedRead(c.TokenFile)
	if err != nil {
		return nil, err
	}
	key, err := loadWallet(c.WalletFile)
	if err != nil {
		return nil, err
	}
	var a artifact
	if err = json.Unmarshal(contractJSON, &a); err != nil {
		return nil, err
	}
	parsed, err := abi.JSON(bytes.NewReader(a.ABI))
	if err != nil {
		return nil, err
	}
	code, err := hex.DecodeString(a.Bytecode)
	if err != nil {
		return nil, err
	}
	runtime, err := hex.DecodeString(a.Runtime)
	if err != nil {
		return nil, err
	}
	ch := &chain{url: c.URL, token: strings.TrimSpace(string(token)), key: key,
		wallet: crypto.PubkeyToAddress(key.PublicKey), abi: parsed, code: code, runtime: runtime,
		client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("RPC redirects are disabled")
		}}, budgetPath: filepath.Join(c.DataDir, "rpc-budget.json"), budgetLimit: c.RPCDailyLimit}
	raw, err := protectedRead(ch.budgetPath)
	if err == nil {
		var saved struct {
			Day  string
			Used int
		}
		if err = json.Unmarshal(raw, &saved); err != nil {
			return nil, err
		}
		if saved.Used < 0 {
			return nil, errors.New("invalid RPC budget")
		}
		ch.budgetDay, ch.budgetUsed = saved.Day, saved.Used
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return ch, nil
}

func hexBytes(b []byte) string { return "0x" + hex.EncodeToString(b) }
func quantity(v uint64) string { return fmt.Sprintf("0x%x", v) }
func number(s string) (uint64, error) {
	if !strings.HasPrefix(s, "0x") || len(s) < 3 {
		return 0, errors.New("invalid RPC quantity")
	}
	return strconv.ParseUint(s[2:], 16, 64)
}

func (c *chain) rpc(ctx context.Context, method string, params any, out any) error {
	if err := c.consumeRPC(); err != nil {
		return err
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.client.Do(req)
	if err != nil {
		return errors.New("BaaS connection unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("BaaS HTTP %d", res.StatusCode)
	}
	var envelope struct {
		Version string          `json:"jsonrpc"`
		ID      int             `json:"id"`
		Result  json.RawMessage `json:"result"`
		Error   *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&envelope); err != nil {
		return errors.New("invalid BaaS response")
	}
	if envelope.Error != nil {
		return fmt.Errorf("BaaS RPC error %d", envelope.Error.Code)
	}
	if envelope.Version != "2.0" || envelope.ID != 1 || len(envelope.Result) == 0 {
		return errors.New("invalid BaaS envelope")
	}
	return json.Unmarshal(envelope.Result, out)
}

// A durable application-wide ceiling protects the shared BaaS allowance even
// against rotating clients and application restarts. Failed requests count.
// This ceiling is not a claim about the account's current remaining allowance.
func (c *chain) consumeRPC() error {
	c.budgetMu.Lock()
	defer c.budgetMu.Unlock()
	if c.budgetPath == "" {
		return nil
	} // isolated tests only
	day := time.Now().UTC().Format("2006-01-02")
	if c.budgetDay != day {
		c.budgetDay = day
		c.budgetUsed = 0
	}
	if c.budgetFrozen || c.budgetUsed >= c.budgetLimit {
		return errors.New("application daily BaaS request ceiling reached")
	}
	c.budgetUsed++
	if err := atomicJSON(c.budgetPath, struct {
		Day  string
		Used int
	}{day, c.budgetUsed}); err != nil {
		c.budgetFrozen = true
		return errors.New("could not persist BaaS request budget")
	}
	return nil
}

type block struct {
	Number       string `json:"number"`
	Hash         string `json:"hash"`
	Timestamp    string `json:"timestamp"`
	BaseFee      string `json:"baseFeePerGas"`
	Transactions []struct {
		Hash  string `json:"hash"`
		To    string `json:"to"`
		From  string `json:"from"`
		Input string `json:"input"`
	} `json:"transactions"`
}

func (c *chain) preflight(ctx context.Context) error {
	var id, price string
	if err := c.rpc(ctx, "eth_chainId", []any{}, &id); err != nil {
		return err
	}
	if id != quantity(chainID) {
		return errors.New("unexpected chain: refusing operation")
	}
	if err := c.rpc(ctx, "eth_gasPrice", []any{}, &price); err != nil {
		return err
	}
	if price != "0x0" {
		return errors.New("nonzero gas price: refusing operation")
	}
	var b *block
	if err := c.rpc(ctx, "eth_getBlockByNumber", []any{"latest", true}, &b); err != nil {
		return err
	}
	if b == nil || b.BaseFee != "0x0" {
		return errors.New("nonzero or missing base fee")
	}
	return nil
}

func (c *chain) checkContract(ctx context.Context, address string) error {
	if !common.IsHexAddress(address) {
		return errors.New("invalid contract address")
	}
	var code string
	if err := c.rpc(ctx, "eth_getCode", []any{address, "latest"}, &code); err != nil {
		return err
	}
	if !strings.EqualFold(code, hexBytes(c.runtime)) {
		return errors.New("contract runtime does not match compiled artifact")
	}
	data, err := c.abi.Pack("signer")
	if err != nil {
		return err
	}
	var result string
	if err = c.rpc(ctx, "eth_call", []any{map[string]string{"to": address, "data": hexBytes(data)}, "latest"}, &result); err != nil {
		return err
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(result, "0x"))
	if err != nil {
		return err
	}
	values, err := c.abi.Unpack("signer", raw)
	if err != nil || len(values) != 1 || values[0].(common.Address) != c.wallet {
		return errors.New("unexpected contract signer")
	}
	return nil
}

type receipt struct {
	Status          string `json:"status"`
	Hash            string `json:"transactionHash"`
	BlockNumber     string `json:"blockNumber"`
	BlockHash       string `json:"blockHash"`
	ContractAddress string `json:"contractAddress"`
}

func (c *chain) receipt(ctx context.Context, hash string) (*receipt, error) {
	var r *receipt
	err := c.rpc(ctx, "eth_getTransactionReceipt", []any{hash}, &r)
	if err == nil && r != nil && (!strings.EqualFold(r.Hash, hash) || r.BlockHash == "") {
		err = errors.New("receipt mismatch")
	}
	return r, err
}

// No send here: the caller MUST persist the hash before calling sendOnce.
func (c *chain) prepare(ctx context.Context, to *common.Address, data []byte) (*types.Transaction, error) {
	if err := c.preflight(ctx); err != nil {
		return nil, err
	}
	var latest, pending string
	if err := c.rpc(ctx, "eth_getTransactionCount", []any{c.wallet.Hex(), "latest"}, &latest); err != nil {
		return nil, err
	}
	if err := c.rpc(ctx, "eth_getTransactionCount", []any{c.wallet.Hex(), "pending"}, &pending); err != nil {
		return nil, err
	}
	if latest != pending {
		return nil, errors.New("wallet already has a pending transaction")
	}
	nonce, err := number(pending)
	if err != nil {
		return nil, err
	}
	call := map[string]string{"from": c.wallet.Hex(), "data": hexBytes(data), "value": "0x0", "gasPrice": "0x0"}
	if to != nil {
		call["to"] = to.Hex()
	}
	var estimate string
	if err = c.rpc(ctx, "eth_estimateGas", []any{call}, &estimate); err != nil {
		return nil, err
	}
	gas, err := number(estimate)
	if err != nil || gas > 1_000_000 {
		return nil, errors.New("unsafe gas estimate")
	}
	tx := types.NewTx(&types.LegacyTx{Nonce: nonce, To: to, Gas: gas + gas/5 + 10000, GasPrice: new(big.Int), Value: new(big.Int), Data: data})
	signer := types.NewEIP155Signer(big.NewInt(chainID))
	signed, err := types.SignTx(tx, signer, c.key)
	if err != nil {
		return nil, err
	}
	sender, err := types.Sender(signer, signed)
	if err != nil || sender != c.wallet {
		return nil, errors.New("signed sender mismatch")
	}
	return signed, nil
}

func (c *chain) sendOnce(ctx context.Context, tx *types.Transaction) error {
	raw, err := tx.MarshalBinary()
	if err != nil {
		return err
	}
	var hash string
	if err = c.rpc(ctx, "eth_sendRawTransaction", []any{hexBytes(raw)}, &hash); err != nil {
		return err
	}
	if !strings.EqualFold(hash, tx.Hash().Hex()) {
		return errors.New("returned transaction hash mismatch")
	}
	return nil
}

type proof struct {
	Digest    string `json:"digest"`
	Status    string `json:"status"`
	Chain     int    `json:"chain"`
	Contract  string `json:"contract"`
	Timestamp uint64 `json:"timestamp,omitempty"`
	Block     uint64 `json:"block,omitempty"`
	BlockHash string `json:"blockHash,omitempty"`
	TxHash    string `json:"txHash,omitempty"`
}

// All successful lookups come from the contract, never from the local journal.
func (c *chain) lookup(ctx context.Context, address, digest string) (*proof, error) {
	d := common.HexToHash(digest)
	data, err := c.abi.Pack("proofs", d)
	if err != nil {
		return nil, err
	}
	var result string
	if err = c.rpc(ctx, "eth_call", []any{map[string]string{"to": address, "data": hexBytes(data)}, "latest"}, &result); err != nil {
		return nil, err
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(result, "0x"))
	if err != nil {
		return nil, err
	}
	values, err := c.abi.Unpack("proofs", raw)
	if err != nil || len(values) != 2 {
		return nil, errors.New("invalid proof response")
	}
	p := &proof{Digest: digest, Status: "absent", Chain: chainID, Contract: address, Timestamp: values[0].(uint64), Block: values[1].(uint64)}
	if p.Timestamp == 0 {
		return p, nil
	}
	var b *block
	if err = c.rpc(ctx, "eth_getBlockByNumber", []any{quantity(p.Block), true}, &b); err != nil {
		return nil, err
	}
	if b == nil || b.Timestamp != quantity(p.Timestamp) || b.Number != quantity(p.Block) {
		return nil, errors.New("canonical block mismatch")
	}
	registered, _ := c.abi.Pack("register", d)
	for _, tx := range b.Transactions {
		if strings.EqualFold(tx.To, address) && strings.EqualFold(tx.From, c.wallet.Hex()) && strings.EqualFold(tx.Input, hexBytes(registered)) {
			p.TxHash = tx.Hash
			break
		}
	}
	if p.TxHash == "" {
		return nil, errors.New("registration transaction not found in canonical block")
	}
	p.Status = "registered"
	p.BlockHash = b.Hash
	return p, nil
}
