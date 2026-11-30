package service

import (
	"fmt"
	"strings"

	"ssrpgtgbot/internal/content"
	"ssrpgtgbot/internal/domain/frames"
)

// Texts renders replies using the editable YAML content. Keeping rendering
// here leaves handlers thin and makes every user-facing string configurable.
type Texts struct {
	c *content.Content
}

func NewTexts(c *content.Content) *Texts { return &Texts{c: c} }

// RulesLink is the answer to /rules.
func (t *Texts) RulesLink() string { return t.c.Texts.RulesLink }

// Rule returns the rule body by key (e.g. "1.1").
func (t *Texts) Rule(key string) (string, bool) { return t.c.Rule(key) }

// RuleNotFound is the callback answer for an unknown rule key.
func (t *Texts) RuleNotFound() string { return t.c.Texts.RuleNotFound }

// AAC is the Stonescript snippet wrapped in <code> for HTML parse mode.
func (t *Texts) AAC() string { return "<code>" + t.c.AAC + "</code>" }

// Manual returns the manual link.
func (t *Texts) Manual() string {
	return fmt.Sprintf("<a href='%s'>%s</a>", t.c.Links.Manual, t.c.Texts.ManualLink)
}

// Dysan returns the guide and video links.
func (t *Texts) Dysan() string {
	return fmt.Sprintf("<a href='%s'>%s</a>\n<a href='%s'>%s</a>",
		t.c.Links.DysanGuide, t.c.Texts.DysanGuideLink,
		t.c.Links.DysanVideo, t.c.Texts.DysanVideoLink)
}

// LB returns the leaderboard link.
func (t *Texts) LB() string {
	return fmt.Sprintf("<a href='%s'>%s</a>", t.c.Links.LB, t.c.Texts.LBLink)
}

// Frames converts "1d 2h 30m 15s 12f" into a number of frames. An empty
// input produces the old bot's "Нет текста для обработки." reply.
func (t *Texts) Frames(input string) string {
	if strings.TrimSpace(input) == "" {
		return t.c.Texts.FramesEmpty
	}
	return fmt.Sprintf(t.c.Texts.FramesResult, frames.Count(input))
}

// Start handles the /start deep link "rule_<key>".
func (t *Texts) Start(arg string) (string, bool) {
	if strings.HasPrefix(arg, "rule_") {
		if text, ok := t.Rule(strings.TrimPrefix(arg, "rule_")); ok {
			return text, true
		}
	}
	return t.c.Texts.StartGreeting, false
}

// Help lists the commands available at the current stage.
func (t *Texts) Help() string {
	return t.c.Texts.HelpTitle + "\n" + strings.Join(t.c.Texts.HelpLines, "\n")
}

// Welcome renders the greeting sent to the plateau topic for a new member.
func (t *Texts) Welcome(mention string) string {
	return fmt.Sprintf(t.c.Welcome.Greeting, mention) + "\n\n" +
		t.c.Welcome.RulesNote + "\n" + t.c.Welcome.QuestionsNote
}

func (t *Texts) WelcomeLog(name string) string {
	return fmt.Sprintf(t.c.Welcome.Log, name)
}

// RefQuotaExceeded is the short self-deleting answer in the referral topic.
func (t *Texts) RefQuotaExceeded() string { return t.c.Ref.QuotaExceeded }

func (t *Texts) RefDeletedBadCode(content string) string {
	return fmt.Sprintf(t.c.Ref.DeletedBadCode, content)
}

// Moderation replies and log templates.

func (t *Texts) NoRights() string         { return t.c.Moderation.NoRights }
func (t *Texts) NoTarget() string         { return t.c.Moderation.NoTarget }
func (t *Texts) UnmuteNoTarget() string   { return t.c.Moderation.UnmuteNoTarget }
func (t *Texts) BanNoTarget() string      { return t.c.Moderation.BanNoTarget }
func (t *Texts) UnbanNoTarget() string    { return t.c.Moderation.UnbanNoTarget }
func (t *Texts) TargetNotFound() string   { return t.c.Moderation.TargetNotFound }
func (t *Texts) TargetNotAllowed() string { return t.c.Moderation.TargetNotAllowed }
func (t *Texts) NotSpecified() string     { return t.c.Moderation.NotSpecified }
func (t *Texts) RestoreFail() string      { return t.c.Moderation.RestoreFail }
func (t *Texts) MuteFail() string         { return t.c.Moderation.MuteFail }
func (t *Texts) UnmuteFail() string       { return t.c.Moderation.UnmuteFail }
func (t *Texts) BanFail() string          { return t.c.Moderation.BanFail }
func (t *Texts) UnbanFail() string        { return t.c.Moderation.UnbanFail }
func (t *Texts) MutesEmpty() string       { return t.c.Moderation.MutesEmpty }
func (t *Texts) MutesFail() string        { return t.c.Moderation.MutesFail }
func (t *Texts) MutesHeader() string      { return t.c.Moderation.MutesHeader }
func (t *Texts) Forever() string          { return t.c.Moderation.Forever }
func (t *Texts) MuteOK(mention string) string {
	return fmt.Sprintf(t.c.Moderation.MuteOK, mention)
}
func (t *Texts) UnmuteOK(mention string) string {
	return fmt.Sprintf(t.c.Moderation.UnmuteOK, mention)
}
func (t *Texts) BanOK(mention string) string {
	return fmt.Sprintf(t.c.Moderation.BanOK, mention)
}
func (t *Texts) UnbanOK(mention string) string {
	return fmt.Sprintf(t.c.Moderation.UnbanOK, mention)
}
func (t *Texts) MutesLine(mention, until string) string {
	return fmt.Sprintf(t.c.Moderation.MutesLine, mention, until)
}
func (t *Texts) LogMute(target, actor, duration, reason string) string {
	return fmt.Sprintf(t.c.Moderation.LogMute, target, actor, duration, reason)
}
func (t *Texts) LogUnmute(target, actor, reason string) string {
	return fmt.Sprintf(t.c.Moderation.LogUnmute, target, actor, reason)
}
func (t *Texts) LogBan(target, actor, reason string) string {
	return fmt.Sprintf(t.c.Moderation.LogBan, target, actor, reason)
}
func (t *Texts) LogUnban(target, actor, reason string) string {
	return fmt.Sprintf(t.c.Moderation.LogUnban, target, actor, reason)
}
