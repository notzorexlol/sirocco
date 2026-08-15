package ratelimit

import (
	"strings"
	"testing"
)

func TestNormalizePreservesMajorParameters(t *testing.T) {
	got := Normalize("POST", "/api/v10/channels/123456/messages/987654")
	want := "POST /api/v10/channels/123456/messages/:id"
	if got != want {
		t.Fatalf("Normalize() = %q, want %q", got, want)
	}
}

func TestNormalizeRedactsWebhookToken(t *testing.T) {
	const token = "super-secret-webhook-token"
	got := Normalize("POST", "/api/v10/webhooks/123456/"+token+"/messages/987654")
	want := "POST /api/v10/webhooks/123456/:token/messages/:id"
	if got != want {
		t.Fatalf("Normalize() = %q, want %q", got, want)
	}
	if strings.Contains(got, token) {
		t.Fatalf("Normalize() leaked webhook token: %q", got)
	}
}

func TestTokenKeyDoesNotExposeToken(t *testing.T) {
	token := "very-secret-token"
	key := TokenKey(token)
	if key == "" || key == token {
		t.Fatalf("bad token key %q", key)
	}
}
