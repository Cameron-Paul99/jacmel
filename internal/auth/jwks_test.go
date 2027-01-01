package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestConcurrentJWKSRefreshSharesCache(t *testing.T) {
	key := mustRSAKey(t)
	var fetches atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := fetches.Add(1)
		if n == 1 {
			close(started)
			<-release
		} else {
			http.Error(w, "jwks unavailable", http.StatusServiceUnavailable)
			return
		}
		jwksHandler(t, key, "kid-1")(w, r)
	}))
	t.Cleanup(server.Close)

	verifier := newJWKSVerifier(server.Client(), server.URL, "https://example.test")

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	lookup := func() {
		defer wg.Done()
		_, err := verifier.key(context.Background(), "kid-1")
		errs <- err
	}

	wg.Add(1)
	go lookup()
	<-started

	wg.Add(1)
	go lookup()
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent lookup failed: %v", err)
		}
	}
	if got := fetches.Load(); got != 1 {
		t.Fatalf("fetches = %d, want 1", got)
	}
}

func TestConcurrentJWKSRefreshSharesFailure(t *testing.T) {
	var fetches atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fetches.Add(1) == 1 {
			close(started)
			<-release
		}
		http.Error(w, "jwks unavailable", http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)

	verifier := newJWKSVerifier(server.Client(), server.URL, "https://example.test")

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	lookup := func() {
		defer wg.Done()
		_, err := verifier.key(context.Background(), "kid-1")
		errs <- err
	}

	wg.Add(1)
	go lookup()
	<-started

	wg.Add(1)
	go lookup()
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err == nil {
			t.Fatal("expected shared refresh failure")
		}
	}
	if got := fetches.Load(); got != 1 {
		t.Fatalf("fetches = %d, want 1", got)
	}

	if _, err := verifier.key(context.Background(), "kid-1"); err == nil {
		t.Fatal("later lookup should retry the provider")
	}
	if got := fetches.Load(); got != 2 {
		t.Fatalf("fetches after retry = %d, want 2", got)
	}
}

func TestJWKSRefreshFailureUsesCachedKey(t *testing.T) {
	key := mustRSAKey(t)
	var fetches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fetches.Add(1) > 1 {
			http.Error(w, "jwks unavailable", http.StatusServiceUnavailable)
			return
		}
		jwksHandler(t, key, "kid-1")(w, r)
	}))
	t.Cleanup(server.Close)

	verifier := newJWKSVerifier(server.Client(), server.URL, "https://example.test")
	if _, err := verifier.key(context.Background(), "kid-1"); err != nil {
		t.Fatalf("initial lookup: %v", err)
	}

	verifier.mu.Lock()
	verifier.fetched = time.Now().Add(-2 * time.Hour)
	verifier.mu.Unlock()

	if _, err := verifier.key(context.Background(), "kid-1"); err != nil {
		t.Fatalf("stale refresh should keep cached key: %v", err)
	}
}
