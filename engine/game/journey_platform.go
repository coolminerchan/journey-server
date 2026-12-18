package game

import "strings"

// Display hint from the successful login only. It never selects the user's
// identity, authorizes a channel or replaces the server's ticket checks.
func journeyPlatform(osVersion string) string {
	name := strings.ToLower(strings.TrimSpace(osVersion))
	if strings.HasPrefix(name, "android") {
		return "Android"
	}
	if strings.HasPrefix(name, "windows") || strings.HasPrefix(name, "microsoft windows") {
		return "Windows"
	}
	return ""
}
