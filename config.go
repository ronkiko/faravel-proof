package main

import (
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
)

type config struct {
	URL, TokenFile, WalletFile, DataDir, Listen, Origin                      string
	DailyRegistrations, RPCDailyLimit                                        int
	ReadPerMinute, WritePerMinute, GlobalReadPerMinute, GlobalWritePerMinute int
	TrustProxy                                                               bool
}

func configuration() (config, error) {
	home, _ := os.UserHomeDir()
	env := func(name, fallback string) string {
		if v := os.Getenv(name); v != "" {
			return v
		}
		return fallback
	}
	c := config{
		URL:        env("PROOF_RPC_URL", "https://blockchain.faravel.app/rpc"),
		TokenFile:  env("PROOF_TOKEN_FILE", filepath.Join(home, ".config/faravel/faravel-proof-dev.token")),
		WalletFile: env("PROOF_WALLET_FILE", filepath.Join(home, ".config/faravel-proof/wallet.key")),
		DataDir:    env("PROOF_DATA_DIR", "data"),
		Listen:     env("PROOF_LISTEN", "127.0.0.1:8095"),
		Origin:     env("PROOF_ORIGIN", "http://127.0.0.1:8095"),
	}
	for _, setting := range []struct {
		name     string
		target   *int
		fallback int
	}{
		{"PROOF_DAILY_REGISTRATIONS", &c.DailyRegistrations, 10},
		{"PROOF_RPC_DAILY_LIMIT", &c.RPCDailyLimit, 1000},
		{"PROOF_READ_PER_MINUTE", &c.ReadPerMinute, 30},
		{"PROOF_WRITE_PER_MINUTE", &c.WritePerMinute, 3},
		{"PROOF_GLOBAL_READ_PER_MINUTE", &c.GlobalReadPerMinute, 90},
		{"PROOF_GLOBAL_WRITE_PER_MINUTE", &c.GlobalWritePerMinute, 10},
	} {
		v, err := strconv.Atoi(env(setting.name, strconv.Itoa(setting.fallback)))
		if err != nil || v < 0 || v > 100000 {
			return config{}, errors.New("invalid nonnegative limit: " + setting.name)
		}
		*setting.target = v
	}
	proxy := env("PROOF_TRUST_LOOPBACK_PROXY", "false")
	if proxy != "true" && proxy != "false" {
		return config{}, errors.New("PROOF_TRUST_LOOPBACK_PROXY must be true or false")
	}
	c.TrustProxy = proxy == "true"
	return c, nil
}

func protectedRead(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("secret must be a regular owner-only file")
	}
	return os.ReadFile(path)
}

func initWallet(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	key, err := crypto.GenerateKey()
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(strings.TrimPrefix(hexBytes(crypto.FromECDSA(key)), "0x") + "\n")
	if err == nil {
		err = f.Sync()
	}
	return err
}

func loadWallet(path string) (*ecdsa.PrivateKey, error) {
	raw, err := protectedRead(path)
	if err != nil {
		return nil, err
	}
	return crypto.HexToECDSA(strings.TrimSpace(string(raw)))
}

// A journal is committed and fsynced BEFORE the sole send attempt. Unknown
// outcomes remain occupied forever until explicitly investigated; no retries.
type attempt struct {
	Hash    string `json:"hash"`
	Address string `json:"address,omitempty"`
	Status  string `json:"status"`
	Day     string `json:"day,omitempty"`
}
type journal struct {
	Deployment *attempt            `json:"deployment,omitempty"`
	Records    map[string]*attempt `json:"records"`
}

func atomicJSON(path string, value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path+".tmp", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(path+".tmp", path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func openJournal(dir string) (*journal, *os.File, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, nil, errors.New("data directory must be owner-only, not a symlink")
	}
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, nil, errors.New("another application instance owns this journal")
	}
	j := &journal{Records: make(map[string]*attempt)}
	raw, err := protectedRead(filepath.Join(dir, "journal.json"))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	} else if err == nil {
		err = json.Unmarshal(raw, j)
	}
	if err == nil && j.Records == nil {
		err = errors.New("invalid journal")
	}
	if err == nil {
		for _, record := range j.Records {
			if record == nil {
				err = errors.New("invalid journal record")
				break
			}
			if record.Day != "" {
				if _, parseErr := time.Parse("2006-01-02", record.Day); parseErr != nil {
					err = errors.New("invalid registration day in journal")
					break
				}
			}
		}
	}
	if err != nil {
		lock.Close()
		return nil, nil, err
	}
	return j, lock, nil
}
