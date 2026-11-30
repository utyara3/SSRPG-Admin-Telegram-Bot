// Package render contains pure HTML helpers shared by services. It does not
// depend on the Telegram SDK.
package render

import (
	"html"
	"strconv"
	"strings"

	"ssrpgtgbot/internal/domain"
)

// Escape protects user-provided names from breaking HTML parse mode.
func Escape(s string) string { return html.EscapeString(s) }

// Mention renders a Telegram user link, preferring the username.
func Mention(u domain.User) string {
	id := strconv.FormatInt(u.ID, 10)
	name := "@" + u.Username
	if u.Username == "" {
		name = strings.TrimSpace(u.FirstName + " " + u.LastName)
		if name == "" {
			name = id
		}
		name = Escape(name)
	}
	return `<a href="tg://user?id=` + id + `">` + name + `</a>`
}

// PlainName is a readable name for logs and text lists.
func PlainName(u domain.User) string {
	if u.Username != "" {
		return "@" + u.Username
	}
	if name := strings.TrimSpace(u.FirstName + " " + u.LastName); name != "" {
		return name
	}
	return strconv.FormatInt(u.ID, 10)
}
