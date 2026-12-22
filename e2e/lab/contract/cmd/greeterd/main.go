// Command greeterd serves the greeter library over HTTP.
package main

import (
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"

	"lab.greeter/greeter"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18321", "listen address")
	flag.Parse()
	if err := run(*addr, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "greeterd:", err)
		os.Exit(1)
	}
}

// run binds addr, logs the address it listens on to stdout, and serves
// until the listener fails. It returns an error if it cannot bind.
func run(addr string, stdout io.Writer) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("cannot listen on %s: %v", addr, err)
	}
	fmt.Fprintf(stdout, "greeterd listening on http://%s\n", ln.Addr())
	srv := &http.Server{Handler: newMux()}
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("serve on %s: %v", addr, err)
	}
	return nil
}

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "ok")
	})
	mux.HandleFunc("/greet", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, greeter.Greet(r.URL.Query().Get("name")))
	})
	return mux
}
