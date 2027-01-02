package httpapi

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	loginAttemptWindow        = 15 * time.Minute
	maxAccountLoginFailures   = 5
	maxSourceLoginFailures    = 50
	maxLoginLimiterSourceKeys = 4096
	maxLoginLimiterUserKeys   = 8192
)

type loginAttemptState struct {
	failures int
	expires  time.Time
}

type loginRateLimiter struct {
	mu       sync.Mutex
	now      func() time.Time
	bySource map[string]loginAttemptState
	byUser   map[string]loginAttemptState
}

func newLoginRateLimiter() *loginRateLimiter {
	return &loginRateLimiter{
		now:      time.Now,
		bySource: make(map[string]loginAttemptState),
		byUser:   make(map[string]loginAttemptState),
	}
}

func (limiter *loginRateLimiter) retryAfter(source, username string) time.Duration {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	now := limiter.now()
	return maxDuration(
		limiter.remainingLocked(limiter.bySource, source, maxSourceLoginFailures, now),
		limiter.remainingLocked(limiter.byUser, username, maxAccountLoginFailures, now),
	)
}

func (limiter *loginRateLimiter) recordFailure(source, username string) {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	now := limiter.now()
	recordLoginFailure(limiter.bySource, source, maxLoginLimiterSourceKeys, now)
	recordLoginFailure(limiter.byUser, username, maxLoginLimiterUserKeys, now)
}

func (limiter *loginRateLimiter) recordSuccess(username string) {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	delete(limiter.byUser, username)
}

func (limiter *loginRateLimiter) remainingLocked(
	attempts map[string]loginAttemptState,
	key string,
	limit int,
	now time.Time,
) time.Duration {
	if key == "" {
		return 0
	}
	state, ok := attempts[key]
	if !ok {
		return 0
	}
	if !now.Before(state.expires) {
		delete(attempts, key)
		return 0
	}
	if state.failures < limit {
		return 0
	}
	return state.expires.Sub(now)
}

func recordLoginFailure(
	attempts map[string]loginAttemptState,
	key string,
	maxEntries int,
	now time.Time,
) {
	if key == "" {
		return
	}
	state, ok := attempts[key]
	if !ok || !now.Before(state.expires) {
		state = loginAttemptState{expires: now.Add(loginAttemptWindow)}
	}
	state.failures++
	attempts[key] = state
	if len(attempts) <= maxEntries {
		return
	}
	pruneExpiredLoginAttempts(attempts, now)
	for len(attempts) > maxEntries {
		var oldestKey string
		var oldestExpiry time.Time
		for candidate, entry := range attempts {
			if oldestKey == "" || entry.expires.Before(oldestExpiry) {
				oldestKey = candidate
				oldestExpiry = entry.expires
			}
		}
		delete(attempts, oldestKey)
	}
}

func pruneExpiredLoginAttempts(attempts map[string]loginAttemptState, now time.Time) {
	for key, state := range attempts {
		if !now.Before(state.expires) {
			delete(attempts, key)
		}
	}
}

func loginUsernameKey(raw string) string {
	const maximumKeyBytes = 256
	key := strings.ToLower(strings.TrimSpace(raw))
	if len(key) > maximumKeyBytes {
		return key[:maximumKeyBytes]
	}
	return key
}

func loginSourceKey(request *http.Request) string {
	remote := strings.TrimSpace(request.RemoteAddr)
	if host, _, err := net.SplitHostPort(remote); err == nil {
		return host
	}
	return remote
}

func maxDuration(first, second time.Duration) time.Duration {
	if second > first {
		return second
	}
	return first
}
