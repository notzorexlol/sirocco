package httpapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/melonly/sirocco/internal/config"
	"github.com/melonly/sirocco/internal/discord"
	"github.com/melonly/sirocco/internal/ratelimit"
)

type fakeUpstream struct{}

func (fakeUpstream) Stats() discord.Stats { return discord.Stats{} }

func (fakeUpstream) Do(ctx context.Context, r *http.Request, body []byte) (*http.Response, discord.Meta, error) {
	resp := &http.Response{StatusCode: http.StatusCreated, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("proxied"))}
	resp.Header.Set("Content-Type", "text/plain")
	return resp, discord.Meta{Status: http.StatusCreated, Headers: map[string]string{"x-ratelimit-limit": "10", "x-ratelimit-remaining": "9", "x-ratelimit-reset-after": "1"}, Latency: time.Millisecond}, nil
}

type countingUpstream struct {
	calls int
}

func (u *countingUpstream) Stats() discord.Stats { return discord.Stats{} }

func (u *countingUpstream) Do(ctx context.Context, r *http.Request, body []byte) (*http.Response, discord.Meta, error) {
	u.calls++
	return fakeUpstream{}.Do(ctx, r, body)
}

func TestHealthAndProxy(t *testing.T) {
	cfg := config.Config{ListenAddress: "127.0.0.1:0", DiscordBaseURL: "https://discord.com", MaxBodyBytes: 1024, HTTP: config.HTTPConfig{RetryLimit: 1, RetryBaseDelay: time.Millisecond, RetryMaxDelay: time.Millisecond}, Rate: config.RateConfig{GlobalRPS: 45}}
	limiter := ratelimit.New(ratelimit.Config{GlobalRPS: 45}, nil)
	server := New(cfg, nil, limiter, fakeUpstream{}, nil)

	health := httptest.NewRecorder()
	server.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/_sirocco/health", nil))
	if health.Code != http.StatusOK || strings.TrimSpace(health.Body.String()) != "ok" {
		t.Fatalf("health code=%d body=%q", health.Code, health.Body.String())
	}

	proxy := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v10/channels/123/messages", strings.NewReader(`{"content":"hi"}`))
	req.Header.Set("Authorization", "Bot token")
	server.ServeHTTP(proxy, req)
	if proxy.Code != http.StatusCreated {
		t.Fatalf("proxy code = %d body=%q", proxy.Code, proxy.Body.String())
	}
	if proxy.Header().Get("X-Sirocco-Route") == "" || proxy.Header().Get("X-Sirocco-Upstream-Status") != "201" {
		t.Fatalf("missing sirocco headers: %#v", proxy.Header())
	}
}

func TestMetaIncludesUpstreamStats(t *testing.T) {
	cfg := config.Config{ListenAddress: "127.0.0.1:0", DiscordBaseURL: "https://discord.com", MaxBodyBytes: 1024, HTTP: config.HTTPConfig{RetryLimit: 1, RetryBaseDelay: time.Millisecond, RetryMaxDelay: time.Millisecond}, Rate: config.RateConfig{GlobalRPS: 45}}
	limiter := ratelimit.New(ratelimit.Config{GlobalRPS: 45}, nil)
	server := New(cfg, nil, limiter, fakeUpstream{}, nil)

	meta := httptest.NewRecorder()
	server.ServeHTTP(meta, httptest.NewRequest(http.MethodGet, "/_sirocco/meta", nil))
	if meta.Code != http.StatusOK {
		t.Fatalf("meta code=%d body=%q", meta.Code, meta.Body.String())
	}
	if !strings.Contains(meta.Body.String(), `"upstream"`) ||
		!strings.Contains(meta.Body.String(), `"total_requests"`) ||
		!strings.Contains(meta.Body.String(), `"transport_generation"`) ||
		!strings.Contains(meta.Body.String(), `"transport_rotations"`) {
		t.Fatalf("meta body missing upstream stats: %s", meta.Body.String())
	}
}

func TestKnownLongRateLimitFailsFastWithoutUpstreamRequest(t *testing.T) {
	cfg := config.Config{
		ListenAddress:  "127.0.0.1:0",
		DiscordBaseURL: "https://discord.com",
		MaxBodyBytes:   1024,
		HTTP: config.HTTPConfig{
			RetryLimit:     1,
			RetryBaseDelay: time.Millisecond,
			RetryMaxDelay:  time.Millisecond,
		},
		Rate: config.RateConfig{
			GlobalRPS: 45,
			MaxWait:   30 * time.Second,
		},
	}
	limiter := ratelimit.New(ratelimit.Config{GlobalRPS: 45}, nil)
	plan := limiter.Plan(http.MethodPost, "/api/v10/guilds/123456/channels", "token")
	_, release := limiter.Acquire(plan, "token", time.Now())
	release(false, ratelimit.ReleaseMeta{
		Status: http.StatusTooManyRequests,
		Headers: map[string]string{
			"retry-after": "86400",
		},
	})
	upstream := &countingUpstream{}
	server := New(cfg, nil, limiter, upstream, nil)

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(
		http.MethodPost,
		"/api/v10/guilds/123456/channels",
		strings.NewReader(`{"name":"blocked"}`),
	)
	req.Header.Set("Authorization", "Bot token")
	server.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("proxy code = %d body=%q", recorder.Code, recorder.Body.String())
	}
	if upstream.calls != 0 {
		t.Fatalf("upstream calls = %d, want 0", upstream.calls)
	}
	if recorder.Header().Get("X-Sirocco-Local-Rate-Limit") != "true" {
		t.Fatalf("missing local rate-limit marker: %#v", recorder.Header())
	}
	if !strings.Contains(recorder.Body.String(), `"retry_after"`) {
		t.Fatalf("missing retry_after body: %s", recorder.Body.String())
	}
}
