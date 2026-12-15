package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVault(t *testing.T) {
	env := []byte("# db\nDB_URL=postgres://x\n\n# api\nTOKEN='a b'\n")
	blob := seal("correct horse battery", "004217", 7, env)
	if len(blob) != hdrLen+padTo+16 || counter(blob) != 7 {
		t.Fatal("bad layout", len(blob), counter(blob))
	}
	if got, err := open(blob, "correct horse battery", "004217"); err != nil || !bytes.Equal(got, env) {
		t.Fatalf("%q %v", got, err)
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

func TestPadding(t *testing.T) {
	// The ciphertext size reveals only which 16 KiB bucket the file falls in.
	for _, n := range []int{padTo - 5, maxEnv} {
		env := bytes.Repeat([]byte("x"), n)
		blob := seal("correct horse battery", "000000", 1, env)
		if (len(blob)-hdrLen-16)%padTo != 0 {
			t.Fatalf("size %d not padded: %d", n, len(blob))
		}
		if got, err := open(blob, "correct horse battery", "000000"); err != nil || len(got) != n {
			t.Fatalf("size %d: got %d, %v", n, len(got), err)
		}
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
	ghFetch = func() ([]byte, error) { return nil, errors.New("gh: not logged in") }

	old, cur := seal("p", "000000", 3, nil), seal("p", "000000", 5, nil)
	embedded = cur
	defer func() { embedded = nil }()

	served = cur
	if _, err := load(false); err != nil {
		t.Fatal(err)
	}
	served = old
	if _, err := load(false); err == nil {
		t.Fatal("rollback accepted")
	}
	status = 500
	if _, err := load(false); err == nil || errors.Is(err, errNotFound) {
		t.Fatal("server error not reported as such:", err)
	}
	status = 404
	if _, err := load(false); err == nil || errors.Is(err, errNotFound) {
		t.Fatal("a 404 with gh failing for another reason must not look like 'no vault':", err)
	}
	ghFetch = func() ([]byte, error) { return nil, errNotFound }
	if _, err := load(false); !errors.Is(err, errNotFound) {
		t.Fatal("want errNotFound, got", err)
	}
	ghFetch = func() ([]byte, error) { return cur, nil } // private repo path
	if b, err := load(false); err != nil || counter(b) != 5 {
		t.Fatal("gh fallback not used", err)
	}
	if b, err := load(true); err != nil || counter(b) != 5 {
		t.Fatal("offline snapshot not used", err)
	}
	embedded = nil
	if _, err := load(true); err == nil || !strings.Contains(err.Error(), "snapshot") {
		t.Fatal("offline without a snapshot must fail:", err)
	}
}
