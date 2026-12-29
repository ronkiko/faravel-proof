package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestDailyQuotaConcurrentDurableAndReadsFree(t *testing.T) {
	f := newFixture(t, false)
	f.app.c.DailyRegistrations = 10
	var wg sync.WaitGroup
	for i := range 25 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, status, err := f.app.register(context.Background(), fmt.Sprintf("0x%064x", i+1))
			if err != nil && status != 429 {
				t.Errorf("unexpected failure %d %v", status, err)
			}
		}()
	}
	wg.Wait()
	if f.sends.Load() != 10 || len(f.app.j.Records) != 10 {
		t.Fatalf("quota bypass: sends %d records %d", f.sends.Load(), len(f.app.j.Records))
	}
	stored, lock, err := openJournal(f.app.c.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	lock.Close()
	f.app.j = stored
	_, status, err := f.app.register(context.Background(), testDigest)
	if err == nil || status != 429 || f.sends.Load() != 10 {
		t.Fatal("quota lost on reload")
	}
	// An already registered proof remains idempotently accessible even via POST
	// after the global new-registration limit has been reached.
	f.included.Store(true)
	p, status, err := f.app.register(context.Background(), testDigest)
	if err != nil || status != 200 || p.Status != "registered" || f.sends.Load() != 10 {
		t.Fatalf("existing proof charged/rejected: %+v %d %v", p, status, err)
	}
	w := request(f.app.handler(), "GET", "/proof/api/proofs/"+testDigest, "")
	if w.Code != 200 || f.app.remaining(time.Now().UTC().Format("2006-01-02")) != 0 {
		t.Fatal("read changed quota")
	}
}

func TestDailyRolloverAndLegacyJournal(t *testing.T) {
	f := newFixture(t, false)
	f.app.c.DailyRegistrations = 10
	for i := range 10 {
		f.app.j.Records[fmt.Sprint(i)] = &attempt{Day: "2026-12-29", Status: "uncertain"}
	}
	f.app.j.Records["legacy"] = &attempt{Status: "confirmed"}
	if f.app.remaining("2026-12-29") != 0 || f.app.remaining("2026-12-30") != 10 {
		t.Fatal("UTC rollover/legacy accounting failed")
	}
	if f.app.remaining("2026-12-28") != 0 {
		t.Fatal("backwards clock reopened quota")
	}
	if err := f.app.save(); err != nil {
		t.Fatal(err)
	}
	j, lock, err := openJournal(f.app.c.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	lock.Close()
	if len(j.Records) != 11 || j.Records["legacy"].Day != "" {
		t.Fatal("legacy history changed")
	}
}

func TestUncertainAttemptsConsumeDailyQuota(t *testing.T) {
	f := newFixture(t, true)
	_, _, err := f.app.register(context.Background(), testDigest)
	if err != nil {
		t.Fatal(err)
	}
	if f.app.remaining(time.Now().UTC().Format("2006-01-02")) != 0 {
		t.Fatal("uncertain attempt did not consume quota")
	}
}

func TestConfigurationLimitsRejectInvalidAndAllowZero(t *testing.T) {
	t.Setenv("PROOF_DAILY_REGISTRATIONS", "-1")
	if _, err := configuration(); err == nil {
		t.Fatal("negative quota accepted")
	}
	t.Setenv("PROOF_DAILY_REGISTRATIONS", "0")
	c, err := configuration()
	if err != nil || c.DailyRegistrations != 0 {
		t.Fatal("write-disable configuration failed")
	}
	f := newFixture(t, false)
	f.app.c.DailyRegistrations = 0
	_, status, err := f.app.register(context.Background(), testDigest)
	if status != 429 || err == nil || f.sends.Load() != 0 {
		t.Fatal("zero limit did not disable new writes")
	}
}

func TestProxyIPTrustBoundary(t *testing.T) {
	for _, tc := range []struct {
		remote string
		trust  bool
		key    string
	}{
		{"127.0.0.1:1234", true, "198.51.100.5"},
		{"127.0.0.1:1234", false, "127.0.0.1"},
		{"192.0.2.2:1234", true, "192.0.2.2"},
	} {
		f := newFixture(t, false)
		f.app.c.TrustProxy = tc.trust
		r := httptest.NewRequest("GET", "http://127.0.0.1:8095/proof/api/config", nil)
		r.RemoteAddr = tc.remote
		r.Header.Set("X-Real-IP", "198.51.100.5")
		w := httptest.NewRecorder()
		f.app.handler().ServeHTTP(w, r)
		if w.Code != 200 || f.app.limits[tc.key] == nil {
			t.Fatalf("wrong proxy trust: %+v %d", tc, w.Code)
		}
	}
}

func TestInvalidJournalDayFailsClosed(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0700)
	b, _ := json.Marshal(journal{Records: map[string]*attempt{"digest": {Day: "nonsense"}}})
	if err := os.WriteFile(filepath.Join(dir, "journal.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	if _, lock, err := openJournal(dir); err == nil {
		lock.Close()
		t.Fatal("invalid quota journal accepted")
	}
}
