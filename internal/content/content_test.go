package content

import (
	"os"
	"strings"
	"testing"
)

func writeFile(path, data string) error { return os.WriteFile(path, []byte(data), 0o600) }

func TestLoadRepositoryFile(t *testing.T) {
	c, err := Load("../../configs/content.yml")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Links.Rules == "" || len(c.Rules) != 12 || len(c.Commands) == 0 {
		t.Fatalf("unexpected content: %+v", c)
	}
	if text, ok := c.Rule("1.1"); !ok || text != "Никаких оскорблений!" {
		t.Fatalf("Rule(1.1) = %q, %v", text, ok)
	}
	if !strings.Contains(c.AAC, "  ?totaltime % 2 = 0\n") {
		t.Fatalf("AAC indentation lost: %q", c.AAC)
	}
	keys := c.RuleKeys()
	if keys[0] != "0" || keys[len(keys)-1] != "3.3" {
		t.Fatalf("unexpected rule order: %v", keys)
	}
}

func TestAdminCommandsAreHiddenFromMenuAndHelp(t *testing.T) {
	c, err := Load("../../configs/content.yml")
	if err != nil {
		t.Fatal(err)
	}
	hidden := []string{"stats", "refstats", "export", "settings"}
	for _, name := range hidden {
		for _, cmd := range c.Commands {
			if cmd.Name == name {
				t.Errorf("command %q must not be published in setMyCommands", name)
			}
		}
		for _, line := range c.Texts.HelpLines {
			if strings.Contains(line, "/"+name) {
				t.Errorf("command %q must not appear in /help: %q", name, line)
			}
		}
	}
}

func TestLoadRejectsBotUsernameInCommandNames(t *testing.T) {
	// A command name must be bare: Telegram clients add the username in the
	// autocomplete menu themselves, and BotCommand.command forbids '@'.
	yaml := `links:
  rules: r
  pin: p
  manual: m
  dysan_guide: g
  dysan_video: v
  lb: l
rules:
  - key: "0"
    text: ok
aac: x
texts:
  rules_link: ok
  frames_result: "%d кадров"
keyboard:
  rules: ok
  back: back
commands:
  - name: rules@MyBot
    description: bad
`
	path := t.TempDir() + "/content.yml"
	if err := writeFile(path, yaml); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "invalid name") {
		t.Fatalf("expected validation error, got %v", err)
	}
}
