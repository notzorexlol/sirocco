package discord

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/melonly/sirocco/internal/config"
)

func TestClientRetriesIdempotentStatus(t *testing.T) {
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer ts.Close()

	base, _ := url.Parse(ts.URL)
	client := NewClientWithHTTP(base, ts.Client(), config.HTTPConfig{RetryLimit: 1, RetryBaseDelay: time.Millisecond, RetryMaxDelay: time.Millisecond}, nil)
	req := httptest.NewRequest(http.MethodGet, "http://proxy.test/api/v10/users/@me", nil)
	resp, meta, err := client.Do(context.Background(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if string(data) != "ok" || meta.Retries != 1 || hits.Load() != 2 {
		t.Fatalf("body=%q retries=%d hits=%d", data, meta.Retries, hits.Load())
	}
}

func TestClientDoesNotRetryPost(t *testing.T) {
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer ts.Close()

	base, _ := url.Parse(ts.URL)
	client := NewClientWithHTTP(base, ts.Client(), config.HTTPConfig{RetryLimit: 3, RetryBaseDelay: time.Millisecond, RetryMaxDelay: time.Millisecond}, nil)
	req := httptest.NewRequest(http.MethodPost, "http://proxy.test/api/v10/channels/1/messages", nil)
	resp, _, err := client.Do(context.Background(), req, []byte(`{"content":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1", hits.Load())
	}
}

func TestClientStats(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(10 * time.Millisecond)
		_, _ = w.Write([]byte("ok"))
	}))
	defer ts.Close()

	base, _ := url.Parse(ts.URL)
	client := NewClientWithHTTP(base, ts.Client(), config.HTTPConfig{RetryLimit: 0, RetryBaseDelay: time.Millisecond, RetryMaxDelay: time.Millisecond}, nil)
	req := httptest.NewRequest(http.MethodGet, "http://proxy.test/api/v10/users/@me", nil)
	resp, meta, err := client.Do(context.Background(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	stats := client.Stats()
	if stats.TotalRequests != 1 {
		t.Fatalf("total_requests = %d, want 1", stats.TotalRequests)
	}
	if stats.TotalDurationSeconds <= 0 || stats.AvgDurationSeconds <= 0 || stats.MaxDurationSeconds <= 0 {
		t.Fatalf("duration stats should be positive: %#v", stats)
	}
	if stats.MaxDurationSeconds < meta.Latency.Seconds() {
		t.Fatalf("max_duration_seconds = %f, latency = %s", stats.MaxDurationSeconds, meta.Latency)
	}
}

func TestClientRotatesTransportAfterTimeoutBurst(t *testing.T) {
	base, _ := url.Parse("https://discord.test")
	var generations atomic.Int32
	var firstHits atomic.Int32
	var secondHits atomic.Int32
	var firstClosed atomic.Int32
	client := newClientWithFactory(base, recoveryConfig(3), nil, func(generation uint64) *transportState {
		generations.Add(1)
		if generation == 1 {
			return &transportState{
				http: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					firstHits.Add(1)
					return nil, timeoutError{}
				})},
				closeIdle:  func() { firstClosed.Add(1) },
				generation: generation,
			}
		}
		return &transportState{
			http: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				secondHits.Add(1)
				return response(http.StatusOK), nil
			})},
			generation: generation,
		}
	})

	req := httptest.NewRequest(http.MethodGet, "http://proxy.test/api/v10/users/@me", nil)
	resp, meta, err := client.Do(context.Background(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if meta.Retries != 3 {
		t.Fatalf("retries = %d, want 3", meta.Retries)
	}
	if firstHits.Load() != 3 || secondHits.Load() != 1 {
		t.Fatalf("generation hits = (%d, %d), want (3, 1)", firstHits.Load(), secondHits.Load())
	}
	if generations.Load() != 2 || firstClosed.Load() == 0 {
		t.Fatalf("generations = %d, first close calls = %d", generations.Load(), firstClosed.Load())
	}

	stats := client.Stats()
	if stats.TransportGeneration != 2 || stats.TransportRotations != 1 {
		t.Fatalf("transport stats = %#v", stats)
	}
	if stats.LastRotationAt == nil || stats.LastRotationReason != "upstream_timeout" {
		t.Fatalf("rotation metadata = %#v", stats)
	}
}

func TestClientTimeoutPostIsNotRetried(t *testing.T) {
	base, _ := url.Parse("https://discord.test")
	var hits atomic.Int32
	client := newClientWithFactory(base, recoveryConfig(1), nil, func(generation uint64) *transportState {
		return &transportState{
			http: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				hits.Add(1)
				return nil, timeoutError{}
			})},
			generation: generation,
		}
	})

	req := httptest.NewRequest(http.MethodPost, "http://proxy.test/api/v10/channels/1/messages", nil)
	_, _, err := client.Do(context.Background(), req, []byte(`{"content":"x"}`))
	if err == nil {
		t.Fatal("expected timeout")
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1", hits.Load())
	}
	if stats := client.Stats(); stats.TransportRotations != 1 {
		t.Fatalf("transport rotations = %d, want 1", stats.TransportRotations)
	}
}

func TestClientCancellationDoesNotRotateTransport(t *testing.T) {
	base, _ := url.Parse("https://discord.test")
	client := newClientWithFactory(base, recoveryConfig(1), nil, func(generation uint64) *transportState {
		return &transportState{
			http: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				<-req.Context().Done()
				return nil, req.Context().Err()
			})},
			generation: generation,
		}
	})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "http://proxy.test/api/v10/users/@me", nil)
	_, _, err := client.Do(ctx, req, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context canceled", err)
	}
	if stats := client.Stats(); stats.TransportGeneration != 1 || stats.TransportRotations != 0 {
		t.Fatalf("transport stats = %#v", stats)
	}
}

func TestClientConcurrentTimeoutBurstRotatesOnce(t *testing.T) {
	base, _ := url.Parse("https://discord.test")
	const requestCount = 12
	started := make(chan struct{}, requestCount)
	release := make(chan struct{})
	var generations atomic.Int32
	client := newClientWithFactory(base, recoveryConfig(3), nil, func(generation uint64) *transportState {
		generations.Add(1)
		return &transportState{
			http: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				if generation == 1 {
					started <- struct{}{}
					<-release
					return nil, timeoutError{}
				}
				return response(http.StatusOK), nil
			})},
			generation: generation,
		}
	})

	var wg sync.WaitGroup
	errs := make(chan error, requestCount)
	for range requestCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "http://proxy.test/api/v10/channels/1/messages", nil)
			_, _, err := client.Do(context.Background(), req, nil)
			errs <- err
		}()
	}
	for range requestCount {
		<-started
	}
	close(release)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err == nil {
			t.Fatal("expected timeout")
		}
	}
	stats := client.Stats()
	if generations.Load() != 2 || stats.TransportGeneration != 2 || stats.TransportRotations != 1 {
		t.Fatalf("generations = %d, stats = %#v", generations.Load(), stats)
	}
}

func recoveryConfig(threshold int) config.HTTPConfig {
	return config.HTTPConfig{
		RequestTimeout:            10 * time.Millisecond,
		RetryLimit:                3,
		RetryBaseDelay:            time.Nanosecond,
		RetryMaxDelay:             time.Nanosecond,
		TransportTimeoutThreshold: threshold,
		TransportTimeoutWindow:    time.Minute,
		TransportRotationCooldown: time.Minute,
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "upstream timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

var _ net.Error = timeoutError{}

func response(status int) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(http.NoBody),
	}
}
