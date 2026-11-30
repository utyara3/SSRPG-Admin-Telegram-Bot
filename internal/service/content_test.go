package service

import (
	"strings"
	"testing"

	"ssrpgtgbot/internal/content"
)

func testContent(t *testing.T) *content.Content {
	t.Helper()
	c, err := content.Load("../../configs/content.yml")
	if err != nil {
		t.Fatalf("load content: %v", err)
	}
	return c
}

func TestRuleText(t *testing.T) {
	c := testContent(t)
	texts := NewTexts(c)
	if text, ok := texts.Rule("1.1"); !ok || text != "Никаких оскорблений!" {
		t.Fatalf("Rule(1.1) = %q, %v", text, ok)
	}
	if _, ok := texts.Rule("9.9"); ok {
		t.Fatal("unknown rule must not be found")
	}
	if len(c.RuleKeys()) != len(c.Rules) {
		t.Fatalf("RuleKeys has %d entries, rules have %d", len(c.RuleKeys()), len(c.Rules))
	}
}

func TestContentIsVerbatim(t *testing.T) {
	c := testContent(t)
	texts := NewTexts(c)
	if !strings.Contains(texts.AAC(), "  ?totaltime % 2 = 0\n") {
		t.Fatalf("AAC indentation was lost: %q", texts.AAC())
	}
	if !strings.HasPrefix(texts.Manual(), "<a href='"+c.Links.Manual+"'>") {
		t.Fatalf("unexpected manual reply: %q", texts.Manual())
	}
	if !strings.Contains(texts.Dysan(), c.Links.DysanVideo) {
		t.Fatalf("dysan reply lacks video: %q", texts.Dysan())
	}
	if !strings.Contains(texts.LB(), c.Links.LB) {
		t.Fatalf("lb reply lacks link: %q", texts.LB())
	}
	if !strings.HasPrefix(texts.RulesLink(), "<a href='"+c.Links.Rules+"'>") ||
		!strings.Contains(texts.RulesLink(), c.Texts.RulesLink) {
		t.Fatalf("rules reply lacks clickable link: %q", texts.RulesLink())
	}
}

func TestFramesText(t *testing.T) {
	texts := NewTexts(testContent(t))
	for _, tc := range []struct {
		text string
		want string
	}{
		{"2m 30s 12f", "4512 кадров"},
		{"1М 15S 3к", "2253 кадров"},
		{"1d 2h 3m 4s 5f", "2813525 кадров"},
		{"", "Нет текста для обработки."},
		{"/frames", "0 кадров"},
	} {
		want := tc.want
		if got := texts.Frames(tc.text); got != want {
			t.Errorf("Frames(%q) = %q, want %q", tc.text, got, want)
		}
	}
}

func TestStartDeepLink(t *testing.T) {
	c := testContent(t)
	texts := NewTexts(c)
	text, ok := texts.Start("rule_3.2")
	want, _ := c.Rule("3.2")
	if !ok || text != want {
		t.Fatalf("Start(rule_3.2) = %q, %v", text, ok)
	}
	if text, ok := texts.Start("rule_unknown"); ok || !strings.Contains(text, "/rules") {
		t.Fatalf("unknown deep link = %q, %v", text, ok)
	}
}
