package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVault(t *testing.T) {
	blob := seal("correct horse battery", "004217", 7, map[string]string{"a": "b"})
	if len(blob) != hdrLen+padTo+16 || counter(blob) != 7 {
		t.Fatal("bad layout", len(blob), counter(blob))
	}
	if kv, err := open(blob, "correct horse battery", "004217"); err != nil || kv["a"] != "b" {
		t.Fatal(kv, err)
	}
	if _, err := open(blob, "correct horse battery", "004218"); err == nil {
		t.Fatal("wrong PIN accepted")
	}
	if _, err := open(blob, "wrong", "004217"); err == nil {
		t.Fatal("wrong password accepted")
	}
	blob[len(magic)+7]++ // forge the counter
	if _, err := open(blob, "correct horse battery", "004217"); err == nil {
		t.Fatal("tampered counter accepted")
	}
}

func TestUnshift(t *testing.T) {
	for _, c := range []struct {
		code   string
		minute int
		pin    string
	}{{"004259", 42, "004217"}, {"000010", 59, "999951"}, {"123456", 0, "123456"}} {
		if got := unshift(c.code, c.minute); got != c.pin {
			t.Errorf("unshift(%s,%d)=%s want %s", c.code, c.minute, got, c.pin)
		}
	}
}

func TestLoad(t *testing.T) {
	var served []byte
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		w.Write(served)
	}))
	defer srv.Close()
	vaultURL = func() string { return srv.URL }
	ghFetch = func() ([]byte, error) { return nil, errors.New("no gh") }

	old, cur := seal("p", "000000", 3, nil), seal("p", "000000", 5, nil)
	embedded = cur

	served = cur
	if _, err := load(false); err != nil {
		t.Fatal(err)
	}
	served = old
	if _, err := load(false); err == nil {
		t.Fatal("rollback accepted")
	}
	status = 404
	if _, err := load(false); err == nil {
		t.Fatal("ran without a fetched vault")
	}
	ghFetch = func() ([]byte, error) { return cur, nil } // private repo path
	if b, err := load(false); err != nil || counter(b) != 5 {
		t.Fatal("gh fallback not used", err)
	}
	if b, err := load(true); err != nil || counter(b) != 5 {
		t.Fatal("offline snapshot not used", err)
	}
}
