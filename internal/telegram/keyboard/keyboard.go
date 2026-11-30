// Package keyboard builds transport-agnostic inline keyboards from domain types.
package keyboard

import (
	"ssrpgtgbot/internal/content"
	"ssrpgtgbot/internal/domain"
)

// Welcome is the two-button keyboard attached to the greeting sent to the
// plateau topic for every new chat member.
func Welcome(c *content.Content) *domain.InlineKeyboard {
	return &domain.InlineKeyboard{Rows: [][]domain.InlineButton{{
		{Text: c.Keyboard.Rules, URL: c.Links.Rules},
		{Text: c.Keyboard.Pin, URL: c.Links.Pin},
	}}}
}
