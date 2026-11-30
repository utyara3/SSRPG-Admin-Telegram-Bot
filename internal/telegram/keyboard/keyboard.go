// Package keyboard builds transport-agnostic inline keyboards from domain types.
package keyboard

import (
	"ssrpgtgbot/internal/content"
	"ssrpgtgbot/internal/domain"
)

// Rules is the single URL button used by the old bot's "Ссылка на правила".
func Rules() *domain.InlineKeyboard {
	return &domain.InlineKeyboard{Rows: [][]domain.InlineButton{{
		{Text: "📜 Правила", URL: content.RulesURL},
	}}}
}

// RuleNav shows the rules link plus callback buttons for every rule key.
func RuleNav() *domain.InlineKeyboard {
	rows := [][]domain.InlineButton{{
		{Text: "📜 Правила", URL: content.RulesURL},
	}}
	const perRow = 4
	for i := 0; i < len(content.RuleKeys); i += perRow {
		end := i + perRow
		if end > len(content.RuleKeys) {
			end = len(content.RuleKeys)
		}
		row := make([]domain.InlineButton, 0, end-i)
		for _, key := range content.RuleKeys[i:end] {
			row = append(row, domain.InlineButton{Text: key, CallbackData: "rule:" + key})
		}
		rows = append(rows, row)
	}
	rows = append(rows, []domain.InlineButton{{Text: "К списку правил", CallbackData: "rules:list"}})
	return &domain.InlineKeyboard{Rows: rows}
}
