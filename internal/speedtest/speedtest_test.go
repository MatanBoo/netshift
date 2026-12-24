package speedtest

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestRunAgainstLocalServer(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, 256*1024))
	})
	mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	r := New(func(ctx context.Context, iface, network, address string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, address)
	})
	r.SetURLs(srv.URL+"/down", srv.URL+"/up")
	r.duration = 400 * time.Millisecond
	r.maxBytes = 512 * 1024

	res, err := r.Run(context.Background(), "eth0", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.DownloadBytes <= 0 || res.UploadBytes <= 0 {
		t.Fatalf("expected transferred bytes, got %+v", res)
	}
	if _, err := r.Run(context.Background(), "eth0", ""); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentRejected(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	mux := http.NewServeMux()
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(started) })
		<-release
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	runner := New(func(ctx context.Context, iface, network, address string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, address)
	})
	runner.SetURLs(srv.URL+"/down", srv.URL+"/up")
	errCh := make(chan error, 1)
	go func() {
		_, err := runner.Run(context.Background(), "eth0", "")
		errCh <- err
	}()
	<-started
	if _, err := runner.Run(context.Background(), "usb0", ""); err == nil {
		t.Fatal("expected concurrent speedtest rejection")
	}
	close(release)
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
}
