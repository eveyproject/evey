package library

import (
	"net/url"
	"strings"
)

// SafeTrailerURL returns raw when it is an absolute https URL with a host and
// no credentials, and "" otherwise. Clients put this link in a <video> source,
// a new tab or the device's app handler: a javascript:, data: or plain http
// link must never reach them, whoever supplied it.
func SafeTrailerURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return ""
	}
	return u.String()
}
