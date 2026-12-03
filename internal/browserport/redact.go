package browserport

import (
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// RedactedValue is the marker that replaces a credential-shaped value.
const RedactedValue = "[REDACTED]"

// ErrRedaction is the sentinel of a redaction that could not prove the output
// is secret-free. The caller fails the command instead of returning the secret
// (design section 6).
var ErrRedaction = errors.New("browserport: evidence redaction failed")

// Redactor removes credential-shaped values from HTML, text, titles and URLs.
// An adapter may supply its own implementation; it MUST return an error rather
// than an unredacted value it cannot classify.
type Redactor func(string) (string, error)

// Credential-shaped names whose `name=value` pairs are redacted.
var credentialKeys = map[string]bool{
	"password": true, "passwd": true, "pwd": true, "secret": true,
	"token": true, "access_token": true, "refresh_token": true, "id_token": true,
	"api_key": true, "apikey": true, "auth": true, "session": true,
	"sessionid": true, "session_id": true, "csrf": true, "csrf_token": true,
	"csrftoken": true, "xsrf": true, "xsrf_token": true, "_csrf": true,
}

// IsCredentialKey reports whether a query/parameter name is credential-shaped.
// The match is case-insensitive; names carrying "token", "secret" or "password"
// are included so a caller cannot sidestep the list with a prefixed name.
func IsCredentialKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if credentialKeys[lower] {
		return true
	}
	return strings.Contains(lower, "token") || strings.Contains(lower, "secret") ||
		strings.Contains(lower, "password") || strings.Contains(lower, "csrf") ||
		strings.Contains(lower, "xsrf") || strings.HasSuffix(lower, "apikey") ||
		strings.HasSuffix(lower, "api_key")
}

var (
	// headerLine matches an HTTP-style header line whose value is a credential.
	// Group 1 is the header name, group 2 the separator, group 3 the value.
	headerLine = regexp.MustCompile(`(?im)^((?:proxy-)?authorization|cookie|set-cookie|x-api-key)(\s*:\s*)([^\r\n]*)`)
	// bearerToken matches a bearer credential anywhere in text.
	bearerToken = regexp.MustCompile(`(?i)(bearer\s+)([A-Za-z0-9._~+/=-]+)`)
	// jwtToken matches a three-part JWT-shaped value.
	jwtToken = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]{4,}`)
	// privateKey matches a PEM private key block.
	privateKey = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)
	// credentialPair matches name=value with an optional opening quote.
	credentialPair = regexp.MustCompile(`(?i)((?:password|passwd|pwd|secret|token|access_token|refresh_token|id_token|api_key|apikey|auth|session|sessionid|session_id|csrf|csrf_token|csrftoken|xsrf|xsrf_token|_csrf)\s*=\s*["']?)([^"'&;<> \t\r\n]+)`)
	// quotedCredentialPair matches a JSON/quoted `"name": "value"` member.
	quotedCredentialPair = regexp.MustCompile(`(?i)("((?:password|passwd|pwd|secret|token|access_token|refresh_token|id_token|api_key|apikey|auth|session|sessionid|session_id|csrf|csrf_token|csrftoken|xsrf|xsrf_token|_csrf))"\s*:\s*")([^"]*)(")`)
	// inputTag matches one HTML input element.
	inputTag = regexp.MustCompile(`(?is)<input\b[^>]*>`)
	// valueAttr matches an attribute value inside an input tag.
	valueAttr = regexp.MustCompile(`(?is)(value\s*=\s*)(?:"([^"]*)"|'([^']*)'|([^"'<> \t\r\n]+))`)
	// sensitiveInputType marks an input whose value never leaves the adapter.
	sensitiveInputType = regexp.MustCompile(`(?is)type\s*=\s*["']?(password|hidden|otp|one-time-code)["']?`)
	// sensitiveInputName marks a named credential input.
	sensitiveInputName = regexp.MustCompile(`(?is)name\s*=\s*["']?([^"'> \t\r\n]+)["']?`)
	// tag is used to derive page text from HTML when a page supplies none.
	anyTag   = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRun = regexp.MustCompile(`[ \t\r\n]+`)
)

// DefaultRedaction removes credential-shaped values from one string. It is
// fail-closed: if a known shape survives replacement, it returns ErrRedaction.
func DefaultRedaction(input string) (string, error) {
	out := input
	// Value-level HTML: password/hidden/OTP inputs never expose their value.
	out = inputTag.ReplaceAllStringFunc(out, func(tag string) string {
		if !sensitiveInputType.MatchString(tag) && !sensitiveInputText(tag) {
			return tag
		}
		return valueAttr.ReplaceAllStringFunc(tag, func(attr string) string {
			sub := valueAttr.FindStringSubmatch(attr)
			if len(sub) == 0 {
				return attr
			}
			return sub[1] + `"` + RedactedValue + `"`
		})
	})
	out = headerLine.ReplaceAllString(out, "${1}${2}"+RedactedValue)
	out = bearerToken.ReplaceAllString(out, "${1}"+RedactedValue)
	out = privateKey.ReplaceAllString(out, "[REDACTED PRIVATE KEY]")
	out = jwtToken.ReplaceAllString(out, RedactedValue)
	out = credentialPair.ReplaceAllString(out, "${1}"+RedactedValue)
	out = quotedCredentialPair.ReplaceAllString(out, "${1}"+RedactedValue+"${4}")
	if err := verifyNoSecrets(out); err != nil {
		return "", err
	}
	return out, nil
}

// sensitiveInputText reports whether an input tag's name is credential-shaped.
func sensitiveInputText(tag string) bool {
	match := sensitiveInputName.FindStringSubmatch(tag)
	if len(match) < 2 {
		return false
	}
	return IsCredentialKey(match[1])
}

// verifyNoSecrets is the fail-closed check after substitution: a known
// credential shape with a non-redacted value means redaction did not prove the
// output secret-free.
func verifyNoSecrets(input string) error {
	for _, match := range credentialPair.FindAllStringSubmatch(input, -1) {
		if len(match) == 3 && match[2] != RedactedValue {
			return fmt.Errorf("%w: a credential parameter survived redaction", ErrRedaction)
		}
	}
	for _, match := range headerLine.FindAllStringSubmatch(input, -1) {
		if len(match) == 4 && strings.TrimSpace(match[3]) != "" && match[3] != RedactedValue {
			return fmt.Errorf("%w: a credential header survived redaction", ErrRedaction)
		}
	}
	for _, match := range bearerToken.FindAllStringSubmatch(input, -1) {
		if len(match) == 3 && match[2] != RedactedValue {
			return fmt.Errorf("%w: a bearer credential survived redaction", ErrRedaction)
		}
	}
	for _, match := range quotedCredentialPair.FindAllStringSubmatch(input, -1) {
		if len(match) == 5 && match[3] != RedactedValue {
			return fmt.Errorf("%w: a quoted credential member survived redaction", ErrRedaction)
		}
	}
	if jwtToken.MatchString(input) {
		return fmt.Errorf("%w: a JWT-shaped value survived redaction", ErrRedaction)
	}
	if privateKey.MatchString(input) {
		return fmt.Errorf("%w: a private key survived redaction", ErrRedaction)
	}
	if inputTag.MatchString(input) {
		// Re-check only tags that are sensitive; a benign value="search" is fine.
		for _, tag := range inputTag.FindAllString(input, -1) {
			if !sensitiveInputType.MatchString(tag) && !sensitiveInputText(tag) {
				continue
			}
			for _, match := range valueAttr.FindAllStringSubmatch(tag, -1) {
				value := ""
				if len(match) >= 5 {
					value = match[2]
					if value == "" {
						value = match[3]
					}
					if value == "" {
						value = match[4]
					}
				}
				if value != "" && value != RedactedValue {
					return fmt.Errorf("%w: a password input value survived redaction", ErrRedaction)
				}
			}
		}
	}
	return nil
}

// secretEncodings returns the common literal forms a known value can take in
// HTML or a URL. It is used both to replace and to verify: a form that survives
// replacement is a redaction failure, never a silent leak. The set is not
// claimed exhaustive; redactKnownValues also decodes HTML entities as a
// fail-closed backstop for an unfamiliar spelling.
func secretEncodings(secret string) []string {
	base := html.EscapeString(secret)
	namedQuote := strings.ReplaceAll(base, "&#34;", "&quot;")
	hexApostrophe := strings.ReplaceAll(base, "&#39;", "&#x27;")
	forms := []string{
		secret,
		url.QueryEscape(secret),
		url.PathEscape(secret),
		base,
		namedQuote,
		hexApostrophe,
		strings.ReplaceAll(namedQuote, "&#39;", "&#x27;"),
		strings.ReplaceAll(base, "&amp;", "&#38;"),
		strings.ReplaceAll(base, "&amp;", "&#x26;"),
	}
	seen := make(map[string]bool, len(forms))
	unique := make([]string, 0, len(forms))
	for _, form := range forms {
		if form == "" || seen[form] {
			continue
		}
		seen[form] = true
		unique = append(unique, form)
	}
	// Replace the longest form first so a short form cannot consume part of a
	// longer encoding and leave the remainder behind.
	sort.Slice(unique, func(i, j int) bool { return len(unique[i]) > len(unique[j]) })
	return unique
}

// redactKnownValues replaces caller-known secrets in every common literal form
// and verifies none survives. It deliberately does not run the credential-shape
// verifier: a URL carries a sanitized `password=redacted` pair that is safe but
// not shape-free.
func redactKnownValues(input string, secrets []string) (string, error) {
	sorted := append([]string(nil), secrets...)
	sort.Slice(sorted, func(i, j int) bool { return len(sorted[i]) > len(sorted[j]) })
	out := input
	for _, secret := range sorted {
		if len(secret) < 4 {
			// A one-to-three byte value is not distinguishable from ordinary
			// page text; an adapter must not report a fill it cannot redact.
			return "", fmt.Errorf("%w: a known fill value is too short to redact", ErrRedaction)
		}
		for _, form := range secretEncodings(secret) {
			out = strings.ReplaceAll(out, form, RedactedValue)
		}
	}
	// A known value that survives in any recognized form means the redactor
	// could not prove the result secret-free. Unescape as a backstop for HTML
	// entity spellings that were not in the replacement set.
	for _, secret := range sorted {
		for _, form := range secretEncodings(secret) {
			if strings.Contains(out, form) {
				return "", fmt.Errorf("%w: a known value survived redaction", ErrRedaction)
			}
		}
		if strings.Contains(html.UnescapeString(out), secret) {
			return "", fmt.Errorf("%w: an HTML-escaped known value survived redaction", ErrRedaction)
		}
	}
	return out, nil
}

// RedactWithValues applies the redactor and then removes caller-known secrets
// (fill values and upload names). Known values are removed in their raw, URL
// and HTML-escaped forms; the redactor runs first so its fail-closed check does
// not see an unknown secret as a benign value.
func RedactWithValues(redactor Redactor, input string, secrets []string) (string, error) {
	if redactor == nil {
		redactor = DefaultRedaction
	}
	out, err := redactor(input)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrRedaction, err)
	}
	out, err = redactKnownValues(out, secrets)
	if err != nil {
		return "", err
	}
	if err := verifyNoSecrets(out); err != nil {
		return "", err
	}
	return out, nil
}

// RedactURL removes userinfo and credential-shaped query values from a URL.
// A URL that cannot be parsed is a redaction failure: returning it verbatim
// could leak a credential.
func RedactURL(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%w: the evidence URL is not parseable", ErrRedaction)
	}
	parsed.User = nil
	if parsed.RawQuery != "" {
		values := parsed.Query()
		for key := range values {
			if IsCredentialKey(key) {
				values.Set(key, "redacted")
			}
		}
		parsed.RawQuery = values.Encode()
	}
	if parsed.Fragment != "" {
		// A fragment can carry an implicit flow token (`#access_token=…`).
		for _, pair := range strings.Split(parsed.Fragment, "&") {
			key, _, found := strings.Cut(pair, "=")
			if found && IsCredentialKey(key) {
				parsed.Fragment = "redacted"
				break
			}
		}
	}
	return parsed.String(), nil
}

// deriveText turns HTML into a coarse text view for pages that supply no text.
func deriveText(html string) string {
	text := anyTag.ReplaceAllString(html, " ")
	text = spaceRun.ReplaceAllString(text, " ")
	return strings.TrimSpace(text)
}
