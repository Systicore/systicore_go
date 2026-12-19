package authn

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/rs/zerolog"
)

const (
	jwksFirstRetryDelay = time.Second
	jwksMaxRetryDelay   = 10 * time.Second
)

// WaitForJWKS is FetchJWKS for a boot that may come before the
// authenticator's: after a host restart every container starts at once, and
// the proxy answers 404 until the authenticator is up. It retries the first
// fetch after 1 s, 2 s, 4 s… (at most 10 s apart) and returns the last error
// when maxWait would pass or ctx ends. A maxWait of 0 is a single attempt,
// which suits development, where a missing authenticator is a mistake to
// report at once.
//
// ctx and timeout are those of FetchJWKS: ctx is the server's lifetime, not
// a boot timeout. Each retry is logged on zerolog.Ctx(ctx).
func WaitForJWKS(ctx context.Context, url string, timeout, maxWait time.Duration) (jwt.Keyfunc, error) {
	return waitForJWKS(ctx, url, timeout, maxWait, jwksFirstRetryDelay)
}

func waitForJWKS(ctx context.Context, url string, timeout, maxWait, delay time.Duration) (jwt.Keyfunc, error) {
	deadline := time.Now().Add(maxWait)
	for attempt := 1; ; attempt++ {
		// An attempt of its own context: a failed one must not leave its
		// background refresh running next to the one that succeeds.
		attemptCtx, stopAttempt := context.WithCancel(ctx)
		keys, err := FetchJWKS(attemptCtx, url, timeout)
		if err == nil {
			context.AfterFunc(ctx, stopAttempt)
			if attempt > 1 {
				zerolog.Ctx(ctx).Info().Str("url", url).Int("attempts", attempt).Msg("JWKS loaded, the authenticator is up")
			}
			return keys, nil
		}
		stopAttempt()
		if ctx.Err() != nil {
			return nil, errors.Join(ctx.Err(), err)
		}
		if maxWait <= 0 {
			return nil, err
		}
		if time.Now().Add(delay).After(deadline) {
			return nil, fmt.Errorf("authn: the authenticator was not available within %s: %w", maxWait, err)
		}
		zerolog.Ctx(ctx).Warn().Err(err).Str("url", url).Dur("retry_in", delay).Msg("JWKS not available yet, waiting for the authenticator")
		select {
		case <-ctx.Done():
			return nil, errors.Join(ctx.Err(), err)
		case <-time.After(delay):
		}
		delay = min(delay*2, jwksMaxRetryDelay)
	}
}
