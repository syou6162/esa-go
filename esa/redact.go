package esa

import (
	"net/url"
	"regexp"
)

func safeURL(endpoint *url.URL) string {
	if endpoint == nil || endpoint.Scheme == "" || endpoint.Host == "" {
		return "<unparseable-url>"
	}
	copyURL := endpoint.Clone()
	copyURL.RawQuery = ""
	copyURL.Fragment = ""
	copyURL.User = nil
	return copyURL.String()
}

var (
	bearerTokenPattern = regexp.MustCompile(`(?i)Bearer\s+[^\s'"]+`)
	authHeaderPattern  = regexp.MustCompile(`(?i)Authorization:\s*[^\n]+`)
	secretQueryPattern = regexp.MustCompile(`(?i)([?&](?:token|api_key|apikey|access_token|refresh_token|client_secret|sig|signature|password|secret)=)[^&\s'"]+`)
	urlPattern         = regexp.MustCompile(`https?://[^\s"'()\[\]{},]+`)
)

// URL redaction removes complete query strings; the fragment pattern below
// also protects scheme-less query fragments that are not recognized as URLs.
func redactSecrets(message string) string {
	message = bearerTokenPattern.ReplaceAllString(message, "Bearer [REDACTED]")
	message = authHeaderPattern.ReplaceAllString(message, "Authorization: [REDACTED]")
	message = urlPattern.ReplaceAllStringFunc(message, func(raw string) string {
		parsed, err := url.Parse(raw)
		if err != nil {
			return "<unparseable-url>"
		}
		return safeURL(parsed)
	})
	return secretQueryPattern.ReplaceAllString(message, "${1}[REDACTED]")
}
