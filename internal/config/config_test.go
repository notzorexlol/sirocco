package config

import (
	"testing"
	"time"
)

func TestLoadCompatibilityEnv(t *testing.T) {
	t.Setenv("PORT", "9090")
	t.Setenv("BIND_IP", "127.0.0.1")
	t.Setenv("DISCORD_BASE_URL", "https://example.test")
	t.Setenv("VALIDATION_ENABLED", "false")
	t.Setenv("REQUEST_TIMEOUT", "250")
	t.Setenv("RATELIMIT_OVERRIDES", "token-a:12,broken,token-b:nope")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddress != "127.0.0.1:9090" {
		t.Fatalf("listen address = %q", cfg.ListenAddress)
	}
	if cfg.DiscordBaseURL != "https://example.test" {
		t.Fatalf("discord base = %q", cfg.DiscordBaseURL)
	}
	if cfg.ValidationEnabled {
		t.Fatal("validation should be disabled")
	}
	if cfg.HTTP.RequestTimeout != 250*time.Millisecond {
		t.Fatalf("request timeout = %s", cfg.HTTP.RequestTimeout)
	}
	if cfg.Rate.TokenRates["token-a"] != 12 {
		t.Fatalf("token override not parsed: %#v", cfg.Rate.TokenRates)
	}
	if cfg.Rate.MaxWait != 30*time.Second {
		t.Fatalf("maximum rate-limit wait = %s", cfg.Rate.MaxWait)
	}
	if cfg.HTTP.TransportTimeoutThreshold != 3 ||
		cfg.HTTP.TransportTimeoutWindow != 10*time.Second ||
		cfg.HTTP.TransportRotationCooldown != 30*time.Second {
		t.Fatalf("unexpected transport recovery defaults: %#v", cfg.HTTP)
	}
}

func TestValidateRejectsBadBaseURL(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.DiscordBaseURL = "://bad"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestLoadTransportRecoveryEnv(t *testing.T) {
	t.Setenv("SIROCCO_TRANSPORT_TIMEOUT_THRESHOLD", "5")
	t.Setenv("SIROCCO_TRANSPORT_TIMEOUT_WINDOW", "12s")
	t.Setenv("SIROCCO_TRANSPORT_ROTATION_COOLDOWN", "45s")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.TransportTimeoutThreshold != 5 {
		t.Fatalf("threshold = %d", cfg.HTTP.TransportTimeoutThreshold)
	}
	if cfg.HTTP.TransportTimeoutWindow != 12*time.Second {
		t.Fatalf("window = %s", cfg.HTTP.TransportTimeoutWindow)
	}
	if cfg.HTTP.TransportRotationCooldown != 45*time.Second {
		t.Fatalf("cooldown = %s", cfg.HTTP.TransportRotationCooldown)
	}
}

func TestValidateTransportRecovery(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	cfg.HTTP.TransportTimeoutThreshold = -1
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected negative threshold validation error")
	}

	cfg.HTTP.TransportTimeoutThreshold = 1
	cfg.HTTP.TransportTimeoutWindow = 0
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected timeout window validation error")
	}

	cfg.HTTP.TransportTimeoutWindow = time.Second
	cfg.HTTP.TransportRotationCooldown = -1
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected rotation cooldown validation error")
	}
}
