// Package keyboard builds transport-agnostic inline keyboards from domain types.
package keyboard

import (
	"ssrpgtgbot/internal/content"
	"ssrpgtgbot/internal/domain"
)

// Rules is the single URL button used by the old bot's "Ссылка на правила".
func Rules(c *content.Content) *domain.InlineKeyboard {
	return &domain.InlineKeyboard{Rows: [][]domain.InlineButton{{
		{Text: c.Keyboard.Rules, URL: c.Links.Rules},
	}}}
}

// RuleNav shows the rules link plus callback buttons for every rule key.
func RuleNav(c *content.Content) *domain.InlineKeyboard {
	rows := [][]domain.InlineButton{{
		{Text: c.Keyboard.Rules, URL: c.Links.Rules},
	}}
	const perRow = 4
	keys := c.RuleKeys()
	for i := 0; i < len(keys); i += perRow {
		end := i + perRow
		if end > len(keys) {
			end = len(keys)
		}
		row := make([]domain.InlineButton, 0, end-i)
		for _, key := range keys[i:end] {
			row = append(row, domain.InlineButton{Text: key, CallbackData: "rule:" + key})
		}
		rows = append(rows, row)
	}
	rows = append(rows, []domain.InlineButton{{Text: c.Keyboard.Back, CallbackData: "rules:list"}})
	return &domain.InlineKeyboard{Rows: rows}
}
