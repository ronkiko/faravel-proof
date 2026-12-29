package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

//go:embed web/*
var web embed.FS

const basePath = "/proof"

type bucket struct {
	since         time.Time
	reads, writes int
}
type cached struct {
	value   *proof
	expires time.Time
}
type app struct {
	c        config
	chain    *chain
	j        *journal
	mu       sync.Mutex
	cache    map[string]cached
	limitsMu sync.Mutex
	limits   map[string]*bucket
	frozen   bool
}

func (a *app) save() error { return atomicJSON(filepath.Join(a.c.DataDir, "journal.json"), a.j) }

// Called under mu. Count durable attempts, including failed/uncertain sends.
// Legacy demo entries without a day remain intact but predate public quotas.
// Future days also count, failing closed if the host clock moves backwards.
func (a *app) remaining(day string) int {
	remaining := a.c.DailyRegistrations
	for _, at := range a.j.Records {
		if at.Day >= day {
			remaining--
		}
	}
	if remaining < 0 {
		return 0
	}
	return remaining
}

func (a *app) deployment(ctx context.Context) (bool, error) {
	d := a.j.Deployment
	if d == nil {
		return false, errors.New("deploy the demonstration contract explicitly first")
	}
	r, err := a.chain.receipt(ctx, d.Hash)
	if err != nil || r == nil {
		return false, err
	}
	if r.Status != "0x1" {
		return false, errors.New("deployment reverted; no automatic redeploy")
	}
	if !strings.EqualFold(d.Address, r.ContractAddress) {
		return false, errors.New("deployment address mismatch")
	}
	if err = a.chain.checkContract(ctx, d.Address); err != nil {
		return false, err
	}
	if d.Status != "confirmed" {
		d.Status = "confirmed"
		if err = a.save(); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (a *app) deploy(ctx context.Context) error {
	if a.j.Deployment != nil {
		return errors.New("deployment already attempted; use -status, never retry")
	}
	tx, err := a.chain.prepare(ctx, nil, a.chain.code)
	if err != nil {
		return err
	}
	a.j.Deployment = &attempt{Hash: tx.Hash().Hex(), Address: crypto.CreateAddress(a.chain.wallet, tx.Nonce()).Hex(), Status: "uncertain"}
	if err = a.save(); err != nil {
		return err
	}
	fmt.Printf("Deployment journaled: %s\nContract: %s\n", tx.Hash().Hex(), a.j.Deployment.Address)
	if err = a.chain.sendOnce(ctx, tx); err != nil {
		return fmt.Errorf("send outcome uncertain; DO NOT RETRY: %w", err)
	}
	a.j.Deployment.Status = "pending"
	if err = a.save(); err != nil {
		return err
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		ok, err := a.deployment(ctx)
		if err != nil {
			return err
		}
		if ok {
			fmt.Println("Deployment confirmed; runtime and signer verified.")
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("receipt deadline; use -status to inspect, never redeploy")
		case <-ticker.C:
		}
	}
}

var digestPattern = regexp.MustCompile(`^0x[0-9a-f]{64}$`)

func normalizeDigest(s string) (string, error) {
	s = strings.ToLower(s)
	if !digestPattern.MatchString(s) || s == "0x"+strings.Repeat("0", 64) {
		return "", errors.New("expected a nonzero SHA-256 digest")
	}
	return s, nil
}

func (a *app) lookup(ctx context.Context, digest string, force bool) (*proof, error) {
	if v, ok := a.cache[digest]; ok && !force && time.Now().Before(v.expires) {
		return v.value, nil
	}
	p, err := a.chain.lookup(ctx, a.j.Deployment.Address, digest)
	if err != nil {
		return nil, err
	}
	if p.Status == "absent" {
		if tx := a.j.Records[digest]; tx != nil {
			p.TxHash = tx.Hash
			p.Status = tx.Status
			r, err := a.chain.receipt(ctx, tx.Hash)
			if err != nil {
				return nil, err
			}
			if r != nil {
				if r.Status == "0x0" {
					p.Status = "reverted"
				} else {
					// A receipt without matching state is NOT success.
					p.Status = "inconsistent"
				}
			}
		}
	}
	if len(a.cache) >= 512 {
		a.cache = make(map[string]cached)
	}
	a.cache[digest] = cached{p, time.Now().Add(20 * time.Second)}
	return p, nil
}

func (a *app) register(ctx context.Context, digest string) (*proof, int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, err := a.lookup(ctx, digest, true)
	if err != nil {
		return nil, 502, err
	}
	if p.Status != "absent" {
		return p, 200, nil
	}
	if a.frozen {
		return nil, 503, errors.New("journal unavailable; writes disabled")
	}
	day := time.Now().UTC().Format("2006-01-02")
	if a.remaining(day) == 0 {
		return nil, http.StatusTooManyRequests, errors.New("общий суточный лимит новых регистраций исчерпан; обновление в 00:00 UTC, проверка существующих доступна")
	}
	if err = a.chain.checkContract(ctx, a.j.Deployment.Address); err != nil {
		return nil, 502, err
	}
	data, err := a.chain.abi.Pack("register", common.HexToHash(digest))
	if err != nil {
		return nil, 500, err
	}
	address := common.HexToAddress(a.j.Deployment.Address)
	tx, err := a.chain.prepare(ctx, &address, data)
	if err != nil {
		return nil, 502, err
	}
	// Preparation may cross UTC midnight; re-evaluate immediately before save.
	day = time.Now().UTC().Format("2006-01-02")
	if a.remaining(day) == 0 {
		return nil, http.StatusTooManyRequests, errors.New("суточный лимит новых регистраций исчерпан")
	}
	at := &attempt{Hash: tx.Hash().Hex(), Status: "uncertain", Day: day}
	a.j.Records[digest] = at
	if err = a.save(); err != nil {
		a.frozen = true
		return nil, 503, errors.New("journal unavailable; nothing sent; writes frozen")
	}
	// Always exactly one call; timeout/error is uncertain, not safe to resend.
	if err = a.chain.sendOnce(ctx, tx); err == nil {
		at.Status = "pending"
	}
	if err = a.save(); err != nil {
		a.frozen = true
	}
	delete(a.cache, digest)
	return &proof{Digest: digest, Status: at.Status, Chain: chainID, Contract: address.Hex(), TxHash: tx.Hash().Hex()}, 202, nil
}

func (a *app) allowed(ip string, write bool) bool {
	a.limitsMu.Lock()
	defer a.limitsMu.Unlock()
	now := time.Now()
	for key, b := range a.limits {
		if now.Sub(b.since) >= time.Minute {
			delete(a.limits, key)
		}
	}
	if len(a.limits) > 4096 {
		return false
	}
	for _, key := range []string{"*", ip} {
		b := a.limits[key]
		if b == nil {
			b = &bucket{since: now}
			a.limits[key] = b
		}
		readMax, writeMax := a.c.ReadPerMinute, a.c.WritePerMinute
		if key == "*" {
			readMax, writeMax = a.c.GlobalReadPerMinute, a.c.GlobalWritePerMinute
		}
		if b.reads >= readMax || (write && b.writes >= writeMax) {
			return false
		}
	}
	for _, key := range []string{"*", ip} {
		a.limits[key].reads++
		if write {
			a.limits[key].writes++
		}
	}
	return true
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func fail(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}

func (a *app) handler() http.Handler {
	assets, _ := fs.Sub(web, "web")
	files := http.FileServer(http.FS(assets))
	expected, _ := url.Parse(a.c.Origin)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if r.Host != expected.Host {
			fail(w, 403, "host not allowed")
			return
		}
		if r.URL.Path == "/" || r.URL.Path == basePath {
			http.Redirect(w, r, basePath+"/", http.StatusSeeOther)
			return
		}
		if !strings.HasPrefix(r.URL.Path, basePath+"/") {
			http.NotFound(w, r)
			return
		}
		r2 := r.Clone(r.Context())
		u := *r.URL
		u.Path = strings.TrimPrefix(u.Path, basePath)
		r2.URL = &u
		r = r2
		if (r.URL.Path == "/health/live" || r.URL.Path == "/health/ready") && r.Method == "GET" {
			a.mu.Lock()
			unavailable := r.URL.Path == "/health/ready" && a.frozen
			a.mu.Unlock()
			if unavailable {
				fail(w, 503, "journal unavailable")
			} else {
				respond(w, 200, map[string]string{"status": "ok"})
			}
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			if r.Method != "GET" && r.Method != "HEAD" {
				fail(w, 405, "method not allowed")
				return
			}
			switch r.URL.Path {
			case "/", "/app.js", "/style.css", "/favicon.svg", "/demo.txt":
				files.ServeHTTP(w, r)
			default:
				if strings.HasPrefix(r.URL.Path, "/p/") {
					if _, err := normalizeDigest(strings.TrimPrefix(r.URL.Path, "/p/")); err == nil {
						r2 := r.Clone(r.Context())
						u := *r.URL
						u.Path = "/"
						r2.URL = &u
						files.ServeHTTP(w, r2)
						return
					}
				}
				http.NotFound(w, r)
			}
			return
		}
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		// Only the explicit loopback proxy may supply the overwritten X-Real-IP.
		if a.c.TrustProxy && net.ParseIP(ip).IsLoopback() {
			if real := net.ParseIP(r.Header.Get("X-Real-IP")); real != nil {
				ip = real.String()
			}
		}
		if !a.allowed(ip, r.Method == "POST") {
			w.Header().Set("Retry-After", "60")
			fail(w, 429, "слишком много запросов; повторите через минуту")
			return
		}
		if r.URL.Path == "/api/config" && r.Method == "GET" {
			a.mu.Lock()
			remaining := a.remaining(time.Now().UTC().Format("2006-01-02"))
			a.mu.Unlock()
			respond(w, 200, map[string]any{"chain": chainID, "contract": a.j.Deployment.Address, "wallet": a.chain.wallet.Hex(), "remaining": remaining, "dailyLimit": a.c.DailyRegistrations, "reset": "00:00 UTC", "network": "Faravel Alpha testnet"})
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/proofs/") {
			http.NotFound(w, r)
			return
		}
		digest, err := normalizeDigest(strings.TrimPrefix(r.URL.Path, "/api/proofs/"))
		if err != nil {
			fail(w, 400, "некорректный SHA-256")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 100*time.Second)
		defer cancel()
		switch r.Method {
		case "GET":
			a.mu.Lock()
			p, err := a.lookup(ctx, digest, false)
			a.mu.Unlock()
			if err != nil {
				fail(w, 502, "не удалось проверить блокчейн: "+err.Error())
				return
			}
			respond(w, 200, p)
		case "POST":
			if r.Header.Get("Origin") != a.c.Origin || r.Header.Get("X-Proof-Request") != "1" || r.Header.Get("Content-Type") != "application/json" {
				fail(w, 403, "same-origin JSON request required")
				return
			}
			var body struct{}
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
			decoder.DisallowUnknownFields()
			if err = decoder.Decode(&body); err != nil {
				fail(w, 400, "expected empty JSON object")
				return
			}
			if err = decoder.Decode(&body); err != io.EOF {
				fail(w, 400, "unexpected request body")
				return
			}
			p, status, err := a.register(ctx, digest)
			if err != nil {
				fail(w, status, err.Error())
				return
			}
			respond(w, status, p)
		default:
			w.Header().Set("Allow", "GET, POST")
			fail(w, 405, "method not allowed")
		}
	})
}

func run() error {
	init := flag.Bool("init-wallet", false, "create a new protected application wallet; no RPC")
	deploy := flag.Bool("deploy", false, "deploy the single authorized demonstration contract")
	status := flag.Bool("status", false, "read deployment receipt and verify contract; never send")
	flag.Parse()
	c, err := configuration()
	if err != nil {
		return err
	}
	if *init {
		return initWallet(c.WalletFile)
	}
	j, lock, err := openJournal(c.DataDir)
	if err != nil {
		return err
	}
	defer lock.Close()
	ch, err := newChain(c)
	if err != nil {
		return err
	}
	a := &app{c: c, chain: ch, j: j, cache: make(map[string]cached), limits: make(map[string]*bucket)}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	if *deploy {
		return a.deploy(ctx)
	}
	if err = ch.preflight(ctx); err != nil {
		return err
	}
	ok, err := a.deployment(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("deployment not yet confirmed; inspect using -status later")
	}
	if *status {
		fmt.Printf("Chain %d, contract %s, signer %s, deployment verified\n", chainID, j.Deployment.Address, ch.wallet.Hex())
		return nil
	}
	u, err := url.Parse(c.Origin)
	host, _, listenErr := net.SplitHostPort(c.Listen)
	if err != nil || listenErr != nil || (host != "127.0.0.1" && host != "::1") || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && u.Host == c.Listen)) {
		return errors.New("listen must be loopback; origin must be matching local HTTP or an explicit HTTPS origin without path")
	}
	server := &http.Server{Addr: c.Listen, Handler: a.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 110 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	fmt.Printf("Faravel Proof: %s%s/ (chain %d; independent DApp)\n", c.Origin, basePath, chainID)
	return server.ListenAndServe()
}

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
