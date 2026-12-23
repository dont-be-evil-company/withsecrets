package secrets

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/aws/smithy-go"
	"github.com/dont-be-evil-company/withsecrets/v2/internal/config"
	vault "github.com/openbao/openbao/api/v2"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type providerPolicy struct {
	throttle config.ThrottleConfig
	backoff  config.BackoffConfig
}

type tokenBucket struct {
	mu     sync.Mutex
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
}

type resilienceRuntime struct {
	now        func() time.Time
	sleep      func(context.Context, time.Duration) error
	randFloat  func() float64
	loadConfig func() (*config.GlobalConfig, error)
}

var (
	runtimeMu sync.Mutex
	runtime   = defaultResilienceRuntime()

	policyMu     sync.Mutex
	policyLoaded bool
	policyHome   string
	policies     map[string]providerPolicy
	limiters     map[string]*tokenBucket
)

func defaultResilienceRuntime() resilienceRuntime {
	return resilienceRuntime{
		now: time.Now,
		sleep: func(ctx context.Context, d time.Duration) error {
			if d <= 0 {
				return nil
			}
			timer := time.NewTimer(d)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
				return nil
			}
		},
		randFloat:  rand.Float64,
		loadConfig: config.LoadGlobalConfig,
	}
}

func resetResilience() {
	runtimeMu.Lock()
	runtime = defaultResilienceRuntime()
	runtimeMu.Unlock()

	policyMu.Lock()
	policyLoaded = false
	policyHome = ""
	policies = nil
	limiters = nil
	policyMu.Unlock()
}

func currentRuntime() resilienceRuntime {
	runtimeMu.Lock()
	defer runtimeMu.Unlock()
	return runtime
}

func policyFor(provider string) providerPolicy {
	if provider == "" || provider == "local" {
		return providerPolicy{}
	}

	home, _ := os.UserHomeDir()

	policyMu.Lock()
	loaded := policyLoaded && policyHome == home
	policyMu.Unlock()

	if !loaded {
		gc, err := currentRuntime().loadConfig()
		if err != nil || gc == nil {
			gc = config.DefaultGlobalConfig()
		}

		nextPolicies := map[string]providerPolicy{}
		if gc.Defaults != nil {
			for name := range gc.Defaults.Providers {
				nextPolicies[name] = providerPolicy{
					throttle: gc.ProviderThrottle(name),
					backoff:  gc.ProviderBackoff(name),
				}
			}
		}

		policyMu.Lock()
		if !policyLoaded || policyHome != home {
			policies = nextPolicies
			limiters = map[string]*tokenBucket{}
			policyLoaded = true
			policyHome = home
		}
		policyMu.Unlock()
	}

	policyMu.Lock()
	defer policyMu.Unlock()
	return policies[provider]
}

func limiterFor(provider string, maxRequestsPerSecond int) *tokenBucket {
	now := currentRuntime().now()

	policyMu.Lock()
	defer policyMu.Unlock()

	if limiters == nil {
		limiters = map[string]*tokenBucket{}
	}
	if existing, ok := limiters[provider]; ok {
		return existing
	}
	rate := float64(maxRequestsPerSecond)
	if rate <= 0 {
		rate = 1
	}
	bucket := &tokenBucket{
		rate:   rate,
		burst:  1,
		tokens: 1,
		last:   now,
	}
	limiters[provider] = bucket
	return bucket
}

func waitThrottle(ctx context.Context, provider string, throttle config.ThrottleConfig) error {
	if !throttle.Enabled {
		return nil
	}
	return limiterFor(provider, throttle.MaxRequestsPerSecond).wait(ctx)
}

func (b *tokenBucket) wait(ctx context.Context) error {
	rt := currentRuntime()
	for {
		b.mu.Lock()
		now := rt.now()
		elapsed := now.Sub(b.last).Seconds()
		if elapsed > 0 {
			b.tokens = math.Min(b.burst, b.tokens+elapsed*b.rate)
			b.last = now
		}
		if b.tokens >= 1 {
			b.tokens--
			b.mu.Unlock()
			return nil
		}
		need := (1 - b.tokens) / b.rate
		b.mu.Unlock()

		wait := time.Duration(need * float64(time.Second))
		if wait < time.Millisecond {
			wait = time.Millisecond
		}
		if err := rt.sleep(ctx, wait); err != nil {
			return err
		}
	}
}

func backoffDelay(cfg config.BackoffConfig, attempt int) time.Duration {
	minDelay := cfg.MinDelay.Duration()
	maxDelay := cfg.MaxDelay.Duration()
	if minDelay <= 0 {
		minDelay = time.Second
	}
	if maxDelay <= 0 {
		maxDelay = 30 * time.Second
	}

	delay := minDelay
	for i := 0; i < attempt; i++ {
		if delay >= maxDelay/2 {
			delay = maxDelay
			break
		}
		delay *= 2
	}
	if delay > maxDelay {
		delay = maxDelay
	}
	if delay < minDelay {
		delay = minDelay
	}
	if delay == minDelay {
		return minDelay
	}

	span := delay - minDelay
	jitter := time.Duration(currentRuntime().randFloat() * float64(span))
	return minDelay + jitter
}

func callProvider[T any](ctx context.Context, provider string, fn func() (T, error)) (T, error) {
	var zero T
	if ctx == nil {
		ctx = context.Background()
	}

	policy := policyFor(provider)
	attempts := 1
	if policy.backoff.Enabled {
		attempts = policy.backoff.MaxRetries + 1
	}

	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if err := waitThrottle(ctx, provider, policy.throttle); err != nil {
			return zero, err
		}

		value, err := fn()
		if err == nil {
			return value, nil
		}
		lastErr = err
		if !policy.backoff.Enabled || attempt == attempts-1 || !isRetryable(err) {
			return zero, err
		}
		if err := currentRuntime().sleep(ctx, backoffDelay(policy.backoff, attempt)); err != nil {
			return zero, err
		}
	}
	return zero, lastErr
}

func callProviderErr(ctx context.Context, provider string, fn func() error) error {
	_, err := callProvider(ctx, provider, func() (struct{}, error) {
		return struct{}{}, fn()
	})
	return err
}

func isRetryable(err error) bool {
	if err == nil || errors.Is(err, iterator.Done) || errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}

	if st, ok := status.FromError(err); ok {
		switch st.Code() {
		case codes.Unavailable, codes.ResourceExhausted, codes.DeadlineExceeded, codes.Aborted, codes.Internal:
			return true
		case codes.NotFound, codes.PermissionDenied, codes.Unauthenticated, codes.InvalidArgument, codes.AlreadyExists, codes.FailedPrecondition:
			return false
		}
	}

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		if retryableAWSCode(apiErr.ErrorCode()) {
			return true
		}
		if permanentAWSCode(apiErr.ErrorCode()) {
			return false
		}
	}

	var respErr *azcore.ResponseError
	if errors.As(err, &respErr) {
		return retryableHTTPStatus(respErr.StatusCode)
	}

	var vaultErr *vault.ResponseError
	if errors.As(err, &vaultErr) {
		return retryableHTTPStatus(vaultErr.StatusCode)
	}

	return retryableErrorText(err.Error())
}

func retryableHTTPStatus(code int) bool {
	switch code {
	case 429, 500, 502, 503, 504:
		return true
	default:
		return false
	}
}

func retryableAWSCode(code string) bool {
	switch strings.ToLower(code) {
	case "throttling", "throttlingexception", "toomanyrequestsexception", "requestlimitexceeded",
		"internalfailure", "internalservererror", "serviceunavailable", "requesttimeout",
		"requesttimeoutexception", "priorrequestnotcomplete", "slowdown":
		return true
	default:
		return false
	}
}

func permanentAWSCode(code string) bool {
	switch strings.ToLower(code) {
	case "resourcenotfoundexception", "invalidparameterexception",
		"accessdeniedexception", "unrecognizedclientexception", "expiredtokenexception",
		"validationexception", "decryptionfailure", "invalidrequestexception":
		return true
	default:
		return false
	}
}

func retryableErrorText(msg string) bool {
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "not found"),
		strings.Contains(lower, "permission denied"),
		strings.Contains(lower, "unauthenticated"),
		strings.Contains(lower, "access denied"),
		strings.Contains(lower, "invalid argument"):
		return false
	case strings.Contains(lower, "rate limit"),
		strings.Contains(lower, "too many requests"),
		strings.Contains(lower, "throttl"),
		strings.Contains(lower, "unavailable"),
		strings.Contains(lower, "timeout"),
		strings.Contains(lower, "temporar"),
		strings.Contains(lower, "connection reset"),
		strings.Contains(lower, "connection refused"),
		strings.Contains(lower, " 429"),
		strings.Contains(lower, " 500"),
		strings.Contains(lower, " 502"),
		strings.Contains(lower, " 503"),
		strings.Contains(lower, " 504"):
		return true
	default:
		return false
	}
}
