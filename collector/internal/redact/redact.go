// Package redact masks sensitive content before it is stored in blobs.
package redact

import (
	"regexp"
	"strings"
)

var (
	// Matches KEY=VALUE patterns with secret-looking keys.
	secretKeyVal = regexp.MustCompile(`(?im)^([A-Z_]{3,}(?:SECRET|TOKEN|KEY|PASSWORD|PASSWD|APIKEY|API_KEY|ACCESS_KEY|AUTH|CREDENTIAL)[A-Z_]*)(\s*=\s*)(.+)$`)
	// Bearer tokens, AWS keys, etc.
	bearerToken = regexp.MustCompile(`(?i)(bearer\s+)[a-zA-Z0-9\-._~+/]+=*`)
	awsKeyPat   = regexp.MustCompile(`AKIA[0-9A-Z]{16}`)
	// Private key blocks.
	pemBlock = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]+-----.*?-----END [A-Z ]+-----`)
)

// SensitivePathPatterns identifies paths that trigger content redaction.
var SensitivePathPatterns = []string{
	".env", "credentials", "secret", ".pem", ".key", ".cert",
	"kubeconfig", "id_rsa", "id_dsa", "id_ed25519", "id_ecdsa",
	".netrc", ".pgpass", "htpasswd", "password",
}

// IsSensitivePath returns true if the file path matches a sensitive pattern.
func IsSensitivePath(path string) bool {
	lower := strings.ToLower(path)
	for _, p := range SensitivePathPatterns {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

const redactedPlaceholder = "[REDACTED]"

// Content redacts secrets from arbitrary text content.
func Content(input []byte) ([]byte, bool) {
	s := string(input)
	orig := s

	s = secretKeyVal.ReplaceAllString(s, "${1}${2}"+redactedPlaceholder)
	s = bearerToken.ReplaceAllString(s, "${1}"+redactedPlaceholder)
	s = awsKeyPat.ReplaceAllString(s, redactedPlaceholder)
	s = pemBlock.ReplaceAllString(s, "-----BEGIN REDACTED-----\n"+redactedPlaceholder+"\n-----END REDACTED-----")

	return []byte(s), s != orig
}

// Prompt redacts secrets from a prompt string (returns truncated + masked).
func Prompt(input string) string {
	out, _ := Content([]byte(input))
	s := string(out)
	const maxLen = 500
	if len(s) > maxLen {
		s = s[:maxLen] + "…"
	}
	return s
}
