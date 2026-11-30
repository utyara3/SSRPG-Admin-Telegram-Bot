package layout

import "testing"

func TestConvert(t *testing.T) {
	for in, want := range map[string]string{
		"Ghbdtn":       "привет",
		"Привет":       "ghbdtn",
		"Vjcrdf":       "москва",
		"qwertyuiop[]": "йцукенгшщзхъ",
		"ЙЦУКЕНГШЩЗХЪ": "qwertyuiop[]",
		"abc 123! def": "фис 123! вуа",
		"":             "",
	} {
		if got := Convert(in); got != want {
			t.Errorf("Convert(%q) = %q, want %q", in, got, want)
		}
	}
}
