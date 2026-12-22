package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthReturnsOK(t *testing.T) {
	srv := httptest.NewServer(newMux())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/health")
	if err != nil {
		t.Fatalf("GET /health: %v", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading /health body: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET /health status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if string(body) != "ok" {
		t.Errorf("GET /health body = %q, want %q", string(body), "ok")
	}
}

// TestGreetUppercaseName pins the same expectation the library's own test
// holds for uppercase input: the service reuses the library, so it carries
// the library's behaviour exactly, including any gap against that test.
func TestGreetUppercaseName(t *testing.T) {
	srv := httptest.NewServer(newMux())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/greet?name=ADA")
	if err != nil {
		t.Fatalf("GET /greet: %v", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading /greet body: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET /greet?name=ADA status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if string(body) != "Hello, Ada!" {
		t.Errorf("GET /greet?name=ADA body = %q, want %q", string(body), "Hello, Ada!")
	}
}

func TestUnknownPathNotFound(t *testing.T) {
	srv := httptest.NewServer(newMux())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/nope")
	if err != nil {
		t.Fatalf("GET /nope: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET /nope status = %d, want %d", resp.StatusCode, http.StatusNotFound)
	}
}

func TestBindFailureReported(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserving a port: %v", err)
	}
	defer ln.Close()

	err = run(ln.Addr().String(), io.Discard)
	if err == nil {
		t.Fatal("run on an already-bound address: want error, got nil")
	}
	if !strings.Contains(err.Error(), ln.Addr().String()) {
		t.Errorf("bind error %q does not name the address %s", err, ln.Addr().String())
	}
}
