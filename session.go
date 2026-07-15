package linksnap

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// Session is a minimal in-process token holder mirroring `@forjio/sdk`'s
// Session — just enough surface for the client to attach a Bearer token
// and refresh it on 401. Persisting credentials to disk (as the Python
// SDK does via INI) is intentionally not implemented here: Go consumers
// either own a CLI that manages its own credential store or are running
// in a server context where in-memory is enough.
//
// All methods are safe for concurrent use. Refresh is single-flight —
// concurrent callers share the same network round-trip, which matters
// because Huudis revokes the entire refresh-token family on reuse.
type Session struct {
	Issuer   string
	ClientID string

	mu           sync.RWMutex
	accessToken  string
	refreshToken string
	expiresAt    int64
	scope        string
	httpClient   *http.Client

	refreshMu       sync.Mutex
	refreshInFlight chan struct{}
	refreshErr      error
}

// SessionOptions seeds a new Session.
type SessionOptions struct {
	Issuer       string
	ClientID     string
	AccessToken  string
	RefreshToken string
	// ExpiresAt is unix epoch seconds. Zero means "unknown" (treated as expired).
	ExpiresAt  int64
	Scope      string
	HTTPClient *http.Client
}

// NewSession constructs a Session. At minimum Issuer + ClientID +
// AccessToken are required; RefreshToken is needed if you want
// auto-refresh on 401 / proactive refresh.
func NewSession(opts SessionOptions) *Session {
	return &Session{
		Issuer:       opts.Issuer,
		ClientID:     opts.ClientID,
		accessToken:  opts.AccessToken,
		refreshToken: opts.RefreshToken,
		expiresAt:    opts.ExpiresAt,
		scope:        opts.Scope,
		httpClient:   opts.HTTPClient,
	}
}

// AccessToken returns the current access token (may be empty if cleared).
func (s *Session) AccessToken() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.accessToken
}

// RefreshToken returns the current refresh token.
func (s *Session) RefreshToken() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.refreshToken
}

// ExpiresAt returns the access token's unix expiry.
func (s *Session) ExpiresAt() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.expiresAt
}

// IsExpired reports whether the access token's expiry has passed.
func (s *Session) IsExpired() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return time.Now().Unix() >= s.expiresAt
}

// WillExpireSoon reports whether the access token expires within
// `bufferSec` seconds from now. Use this for proactive refresh.
func (s *Session) WillExpireSoon(bufferSec int64) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return time.Now().Unix()+bufferSec >= s.expiresAt
}

// SetTokens replaces the in-memory tokens (e.g. after a fresh device flow).
func (s *Session) SetTokens(accessToken, refreshToken string, expiresAt int64, scope string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.accessToken = accessToken
	if refreshToken != "" {
		s.refreshToken = refreshToken
	}
	s.expiresAt = expiresAt
	if scope != "" {
		s.scope = scope
	}
}

// Refresh exchanges the stored refresh token for a new access token.
// Single-flight: concurrent callers wait on the same in-flight request.
func (s *Session) Refresh(ctx context.Context) error {
	s.refreshMu.Lock()
	if s.refreshInFlight != nil {
		ch := s.refreshInFlight
		s.refreshMu.Unlock()
		<-ch
		s.refreshMu.Lock()
		err := s.refreshErr
		s.refreshMu.Unlock()
		return err
	}
	ch := make(chan struct{})
	s.refreshInFlight = ch
	s.refreshErr = nil
	s.refreshMu.Unlock()

	defer func() {
		s.refreshMu.Lock()
		s.refreshInFlight = nil
		close(ch)
		s.refreshMu.Unlock()
	}()

	s.mu.RLock()
	rt := s.refreshToken
	issuer := s.Issuer
	clientID := s.ClientID
	scope := s.scope
	httpClient := s.httpClient
	s.mu.RUnlock()
	if rt == "" {
		err := newErr("NO_REFRESH_TOKEN", "session has no refresh_token")
		s.refreshMu.Lock()
		s.refreshErr = err
		s.refreshMu.Unlock()
		return err
	}
	tokens, err := RefreshAccessToken(ctx, RefreshAccessTokenOptions{
		Issuer: issuer, ClientID: clientID, RefreshToken: rt, Scope: scope, HTTPClient: httpClient,
	})
	if err != nil {
		s.refreshMu.Lock()
		s.refreshErr = err
		s.refreshMu.Unlock()
		return err
	}
	s.SetTokens(tokens.AccessToken, tokens.RefreshToken, tokens.ExpiresAt, tokens.Scope)
	return nil
}
