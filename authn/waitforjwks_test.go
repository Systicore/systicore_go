package authn

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const oneKeySet = `{"keys":[{"kty":"OKP","crv":"Ed25519","alg":"EdDSA","use":"sig","kid":"k1","x":"11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"}]}`

// startingAuthenticator answers 404, as the proxy does, to the first
// failures requests and serves a key after that.
func startingAuthenticator(t *testing.T, failures int32) (string, *atomic.Int32) {
	t.Helper()
	requests := new(atomic.Int32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) <= failures {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(oneKeySet))
	}))
	t.Cleanup(server.Close)
	return server.URL + "/jwks", requests
}

func TestWaitForJWKSRetriesUntilTheAuthenticatorIsUp(t *testing.T) {
	url, requests := startingAuthenticator(t, 3)
	keys, err := waitForJWKS(t.Context(), url, time.Second, time.Minute, time.Millisecond)
	if err != nil || keys == nil {
		t.Fatalf("waitForJWKS = %v, %v; want the keys", keys != nil, err)
	}
	if got := requests.Load(); got != 4 {
		t.Errorf("requests = %d, want 4", got)
	}
}

func TestWaitForJWKSGivesUpAfterMaxWait(t *testing.T) {
	url, _ := startingAuthenticator(t, 1<<30)
	keys, err := waitForJWKS(t.Context(), url, time.Second, 30*time.Millisecond, time.Millisecond)
	if err == nil || keys != nil {
		t.Fatalf("waitForJWKS = %v, %v; want an error", keys != nil, err)
	}
}

func TestWaitForJWKSWithoutMaxWaitIsASingleAttempt(t *testing.T) {
	url, requests := startingAuthenticator(t, 1)
	if _, err := WaitForJWKS(t.Context(), url, time.Second, 0); err == nil {
		t.Fatal("WaitForJWKS = nil error, want the first attempt's")
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("requests = %d, want 1", got)
	}
}

func TestWaitForJWKSStopsWithTheContext(t *testing.T) {
	url, _ := startingAuthenticator(t, 1<<30)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	started := time.Now()
	_, err := waitForJWKS(ctx, url, time.Second, time.Hour, time.Minute)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Errorf("returned after %s, want right after the cancel", elapsed)
	}
}
