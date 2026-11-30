// Package layout converts text typed in the wrong keyboard layout (en <-> ru).
// It mirrors the old bot's table: the case is lost (everything is lowercased)
// and characters outside the table are left as they are.
package layout

import (
	"strings"
	"unicode"
)

const (
	enLetters = "qwertyuiop[]asdfghjkl;'zxcvbnm,./"
	ruLetters = "йцукенгшщзхъфывапролджэячсмитьбю."
)

var (
	enToRU = make(map[rune]rune, len(enLetters)+2)
	ruToEN = make(map[rune]rune, len(ruLetters)+2)
)

func init() {
	ruRunes := []rune(ruLetters)
	for i, en := range enLetters {
		enToRU[en] = ruRunes[i]
		ruToEN[ruRunes[i]] = en
	}
	// The extra key next to `ё`/`~`; the old table did not preserve case.
	enToRU['`'] = 'ё'
	ruToEN['ё'] = '`'
}

// Convert returns the text with every mapped character replaced by its
// counterpart in the other layout. The result is lowercase, as in the old bot.
func Convert(s string) string {
	return strings.Map(func(r rune) rune {
		lower := unicode.ToLower(r)
		if to, ok := enToRU[lower]; ok {
			return to
		}
		if to, ok := ruToEN[lower]; ok {
			return to
		}
		return lower
	}, s)
}
