package redact

import "testing"

func TestDiscordPath(t *testing.T) {
	tests := map[string]string{
		"/api/v10/channels/123/messages":                        "/api/v10/channels/123/messages",
		"/api/v10/webhooks/123/secret-token":                    "/api/v10/webhooks/123/[redacted]",
		"/api/v10/webhooks/123/secret-token/messages/@original": "/api/v10/webhooks/123/[redacted]/messages/@original",
		"/api/v10/interactions/456/interaction-token/callback":  "/api/v10/interactions/456/[redacted]/callback",
		"/api/v10/webhooks/123":                                 "/api/v10/webhooks/123",
		"/api/v10/interactions/456":                             "/api/v10/interactions/456",
	}

	for input, expected := range tests {
		if actual := DiscordPath(input); actual != expected {
			t.Errorf("DiscordPath(%q) = %q, want %q", input, actual, expected)
		}
	}
}

func TestDiscordText(t *testing.T) {
	path := "/api/v10/webhooks/123/secret-token/messages/@original"
	input := `Post "https://discord.com/api/v10/webhooks/123/secret-token/messages/@original": upstream timeout`
	expected := `Post "https://discord.com/api/v10/webhooks/123/[redacted]/messages/@original": upstream timeout`

	if actual := DiscordText(input, path); actual != expected {
		t.Fatalf("DiscordText() = %q, want %q", actual, expected)
	}
}
