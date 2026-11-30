package service

import (
	"strings"
	"testing"

	"ssrpgtgbot/internal/content"
)

func TestRuleText(t *testing.T) {
	if text, ok := RuleText("1.1"); !ok || text != "Никаких оскорблений!" {
		t.Fatalf("RuleText(1.1) = %q, %v", text, ok)
	}
	if _, ok := RuleText("9.9"); ok {
		t.Fatal("unknown rule must not be found")
	}
	if len(content.RuleKeys) != len(content.Rules) {
		t.Fatalf("RuleKeys has %d entries, RULES has %d", len(content.RuleKeys), len(content.Rules))
	}
}

func TestContentIsVerbatim(t *testing.T) {
	if !strings.Contains(AACText(), "  ?totaltime % 2 = 0\n") {
		t.Fatalf("AAC indentation was lost: %q", AACText())
	}
	if !strings.HasPrefix(ManualText(), "<a href='"+content.ManualURL+"'>") {
		t.Fatalf("unexpected manual reply: %q", ManualText())
	}
	if !strings.Contains(DysanText(), content.DysanVideoURL) {
		t.Fatalf("dysan reply lacks video: %q", DysanText())
	}
	if !strings.Contains(LBText(), content.LBURL) {
		t.Fatalf("lb reply lacks link: %q", LBText())
	}
}

func TestFramesText(t *testing.T) {
	for _, tc := range []struct {
		text string
		want string
	}{
		{"2m 30s 12f", "4512 кадров"},
		{"1М 15S 3к", "2253 кадров"},
		{"", "Нет текста для обработки."},
		{"/frames", "0 кадров"},
	} {
		if got := FramesText(tc.text); got != tc.want {
			t.Errorf("FramesText(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestStartDeepLink(t *testing.T) {
	text, ok := StartText("rule_3.2")
	if !ok || text != content.Rules["3.2"] {
		t.Fatalf("StartText(rule_3.2) = %q, %v", text, ok)
	}
	if text, ok := StartText("rule_unknown"); ok || !strings.Contains(text, "/rules") {
		t.Fatalf("unknown deep link = %q, %v", text, ok)
	}
}
