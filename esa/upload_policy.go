package esa

import (
	"net/url"
	"strconv"
	"strings"
)

// Validate both URLs before sending the file. Never include a signed URL or
// a parse error containing its raw value in diagnostics.
func validAttachmentURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") ||
		u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, " \t\r\n") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	// Parse leaves the query opaque. Check percent escapes without rewriting it.
	_, err = url.QueryUnescape(u.RawQuery)
	return err == nil
}
