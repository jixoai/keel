package mediajobs

import (
	"regexp"

	"github.com/jixoai/keel/internal/logsafe"
)

// urlPattern matches absolute http(s) URLs in provider/transport error text.
// Transport errors commonly include the request URL ("Post \"https://...\""),
// and an external job's error envelope must not expose the provider host.
var urlPattern = regexp.MustCompile(`https?://[^\s"'<>]+`)

// sanitizeErrorMessage is the last boundary before an error enters the job
// journal or the HTTP response: credential-shaped substrings are redacted, and
// absolute provider URLs are replaced with a stable placeholder.
func sanitizeErrorMessage(message string) string {
	return urlPattern.ReplaceAllString(logsafe.Redact(message), "[redacted-url]")
}
