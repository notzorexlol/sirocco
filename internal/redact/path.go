package redact

import "strings"

// DiscordPath removes secret-bearing token segments while preserving enough
// route context for useful logs and validation errors.
func DiscordPath(path string) string {
	segments := strings.Split(path, "/")
	for index, segment := range segments {
		switch segment {
		case "webhooks", "interactions":
			tokenIndex := index + 2
			if tokenIndex < len(segments) && segments[tokenIndex] != "" {
				segments[tokenIndex] = "[redacted]"
			}
		}
	}
	return strings.Join(segments, "/")
}

// DiscordText removes any secret-bearing token segments found in path from
// arbitrary error text that may contain the full request URL.
func DiscordText(text, path string) string {
	return replaceSecrets(text, path)
}

func replaceSecrets(text, path string) string {
	secrets := secretSegments(path)
	for _, secret := range secrets {
		text = strings.ReplaceAll(text, secret, "[redacted]")
	}
	return text
}

func secretSegments(path string) []string {
	segments := strings.Split(path, "/")
	secrets := make([]string, 0, 1)
	for index, segment := range segments {
		switch segment {
		case "webhooks", "interactions":
			tokenIndex := index + 2
			if tokenIndex < len(segments) && segments[tokenIndex] != "" {
				secrets = append(secrets, segments[tokenIndex])
			}
		}
	}
	return secrets
}
