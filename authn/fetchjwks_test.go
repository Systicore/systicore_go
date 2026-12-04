package authn

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// jwksServer serves body with status at /jwks.
func jwksServer(t *testing.T, status int, body string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server.URL + "/jwks"
}

func TestFetchJWKSLoadsTheKeys(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	set := fmt.Sprintf(`{"keys":[{"kty":"OKP","crv":"Ed25519","alg":"EdDSA","use":"sig","kid":"k1","x":%q}]}`,
		base64.RawURLEncoding.EncodeToString(public))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	keyfunc, err := FetchJWKS(ctx, jwksServer(t, http.StatusOK, set), 5*time.Second)
	if err != nil {
		t.Fatalf("FetchJWKS: %v", err)
	}
	token := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{"sub": "1"})
	token.Header["kid"] = "k1"
	signed, err := token.SignedString(private)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jwt.Parse(signed, keyfunc); err != nil {
		t.Fatalf("a token of the served key does not verify: %v", err)
	}
}

// A server that booted while the authenticator was still starting must
// not run with no keys: every token would get a 401 until the hourly
// refresh.
func TestFetchJWKSFailsWithoutKeys(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for name, url := range map[string]string{
		"404 from the proxy": jwksServer(t, http.StatusNotFound, `404 page not found`),
		"server error":       jwksServer(t, http.StatusInternalServerError, `{}`),
		"empty set":          jwksServer(t, http.StatusOK, `{"keys":[]}`),
		"unreachable":        "http://127.0.0.1:1/jwks",
	} {
		keyfunc, err := FetchJWKS(ctx, url, 2*time.Second)
		if err == nil || keyfunc != nil {
			t.Errorf("%s: FetchJWKS = %v, nil error; want an error", name, keyfunc != nil)
		}
		if name == "empty set" && !errors.Is(err, ErrNoKeys) {
			t.Errorf("empty set: err = %v, want ErrNoKeys", err)
		}
	}
}
