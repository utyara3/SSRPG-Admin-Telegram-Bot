// Package content loads the bot's editable texts, links, rules and command
// descriptions from a YAML file. The file contains no secrets and is safe to
// commit to a public repository.
package content

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Content is the full set of editable, non-secret bot data.
type Content struct {
	Links      Links        `yaml:"links"`
	Rules      []Rule       `yaml:"rules"`
	AAC        string       `yaml:"aac"`
	Texts      Texts        `yaml:"texts"`
	Keyboard   Keyboard     `yaml:"keyboard"`
	Commands   []BotCommand `yaml:"commands"`
	Moderation Moderation   `yaml:"moderation"`
	Welcome    Welcome      `yaml:"welcome"`
	Ref        Ref          `yaml:"ref"`
	Admin      Admin        `yaml:"admin"`

	ruleIndex map[string]int
}

// Links are copied verbatim from the old bot.
type Links struct {
	Rules      string `yaml:"rules"`
	Pin        string `yaml:"pin"`
	Manual     string `yaml:"manual"`
	DysanGuide string `yaml:"dysan_guide"`
	DysanVideo string `yaml:"dysan_video"`
	LB         string `yaml:"lb"`
}

// Rule is one numbered rule; the file order is the navigation order.
type Rule struct {
	Key  string `yaml:"key"`
	Text string `yaml:"text"`
}

// Texts are user-facing reply strings. Format placeholders (%s, %d) are
// documented in configs/content.yml.
type Texts struct {
	RulesLink      string   `yaml:"rules_link"`
	ManualLink     string   `yaml:"manual_link"`
	DysanGuideLink string   `yaml:"dysan_guide_link"`
	DysanVideoLink string   `yaml:"dysan_video_link"`
	LBLink         string   `yaml:"lb_link"`
	FramesEmpty    string   `yaml:"frames_empty"`
	FramesResult   string   `yaml:"frames_result"`
	StartGreeting  string   `yaml:"start_greeting"`
	RuleNotFound   string   `yaml:"rule_not_found"`
	HelpTitle      string   `yaml:"help_title"`
	HelpLines      []string `yaml:"help_lines"`
}

// Keyboard holds inline button captions.
type Keyboard struct {
	Rules string `yaml:"rules"`
	Pin   string `yaml:"pin"`
}

// BotCommand is one entry of setMyCommands. Telegram only accepts lowercase
// ASCII letters, digits and underscores as a command name.
type BotCommand struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

// Moderation holds replies and log templates for moderation commands.
type Moderation struct {
	NoRights         string `yaml:"no_rights"`
	NoTarget         string `yaml:"no_target"`
	UnmuteNoTarget   string `yaml:"unmute_no_target"`
	BanNoTarget      string `yaml:"ban_no_target"`
	UnbanNoTarget    string `yaml:"unban_no_target"`
	TargetNotFound   string `yaml:"target_not_found"`
	TargetNotAllowed string `yaml:"target_not_allowed"`
	NotSpecified     string `yaml:"not_specified"`
	RestoreFail      string `yaml:"restore_fail"`
	MuteOK           string `yaml:"mute_ok"`
	MuteFail         string `yaml:"mute_fail"`
	UnmuteOK         string `yaml:"unmute_ok"`
	UnmuteFail       string `yaml:"unmute_fail"`
	BanOK            string `yaml:"ban_ok"`
	BanFail          string `yaml:"ban_fail"`
	UnbanOK          string `yaml:"unban_ok"`
	UnbanFail        string `yaml:"unban_fail"`
	UnbanRestoreFail string `yaml:"unban_restore_fail"`
	MutesEmpty       string `yaml:"mutes_empty"`
	MutesFail        string `yaml:"mutes_fail"`
	MutesHeader      string `yaml:"mutes_header"`
	MutesLine        string `yaml:"mutes_line"`
	Forever          string `yaml:"forever"`
	LogMute          string `yaml:"log_mute"`
	LogUnmute        string `yaml:"log_unmute"`
	LogBan           string `yaml:"log_ban"`
	LogUnban         string `yaml:"log_unban"`
}

// Welcome and Ref are reserved for stage 4 but live here so all editable
// texts have a single home.
type Welcome struct {
	Greeting      string `yaml:"greeting"`
	RulesNote     string `yaml:"rules_note"`
	QuestionsNote string `yaml:"questions_note"`
	Log           string `yaml:"log"`
}

type Ref struct {
	DeletedBadCode string `yaml:"deleted_bad_code"`
	QuotaExceeded  string `yaml:"quota_exceeded"`
}

// Admin holds the texts of the hidden admin commands. The command names are
// deliberately absent from Commands: they stay out of setMyCommands and /help.
type Admin struct {
	NoRights             string `yaml:"no_rights"`
	Fail                 string `yaml:"fail"`
	ExportFail           string `yaml:"export_fail"`
	SettingsFail         string `yaml:"settings_fail"`
	SettingsUsage        string `yaml:"settings_usage"`
	SettingsUnknownFlag  string `yaml:"settings_unknown_flag"`
	SettingsUnknownValue string `yaml:"settings_unknown_value"`
	SettingsTitle        string `yaml:"settings_title"`
	SettingsLine         string `yaml:"settings_line"`
	SettingsChanged      string `yaml:"settings_changed"`
	Enabled              string `yaml:"enabled"`
	Disabled             string `yaml:"disabled"`
	FlagWelcome          string `yaml:"flag_welcome"`
	FlagRef              string `yaml:"flag_ref"`
	StatsTitle           string `yaml:"stats_title"`
	StatsPeriod          string `yaml:"stats_period"`
	StatsUsers           string `yaml:"stats_users"`
	StatsActivity        string `yaml:"stats_activity"`
	StatsTopCommands     string `yaml:"stats_top_commands"`
	StatsModeration      string `yaml:"stats_moderation"`
	StatsAuto            string `yaml:"stats_auto"`
	StatsRef             string `yaml:"stats_ref"`
	RefStatsTitle        string `yaml:"refstats_title"`
	RefStatsPeriod       string `yaml:"refstats_period"`
	RefStatsDay          string `yaml:"refstats_day"`
	RefStatsTop          string `yaml:"refstats_top"`
	RefStatsEmpty        string `yaml:"refstats_empty"`
	None                 string `yaml:"none"`
	ExportCaption        string `yaml:"export_caption"`
}

var commandNameRE = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)

// Load reads path, falling back to ./<basename> in the current directory when
// path itself does not exist (mirrors the .env lookup). An explicit absolute
// path is never replaced by a fallback.
func Load(path string) (*Content, error) {
	if strings.TrimSpace(path) == "" {
		path = "configs/content.yml"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) || filepath.IsAbs(path) {
			return nil, fmt.Errorf("content: read %s: %w", path, err)
		}
		fallback := filepath.Base(path)
		data, err = os.ReadFile(fallback)
		if err != nil {
			return nil, fmt.Errorf("content: read %s (also tried %s): %w", path, fallback, err)
		}
	}

	c := &Content{}
	if err := yaml.Unmarshal(data, c); err != nil {
		return nil, fmt.Errorf("content: parse YAML: %w", err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// Validate checks the invariants the rest of the bot relies on.
func (c *Content) Validate() error {
	var problems []string
	for name, value := range map[string]string{
		"links.rules": c.Links.Rules, "links.pin": c.Links.Pin,
		"links.manual": c.Links.Manual, "links.dysan_guide": c.Links.DysanGuide,
		"links.dysan_video": c.Links.DysanVideo, "links.lb": c.Links.LB,
		"aac": c.AAC, "texts.rules_link": c.Texts.RulesLink,
		"texts.frames_result": c.Texts.FramesResult,
		"keyboard.rules":      c.Keyboard.Rules, "keyboard.pin": c.Keyboard.Pin,
		"moderation.no_rights": c.Moderation.NoRights, "moderation.no_target": c.Moderation.NoTarget,
		"moderation.log_mute": c.Moderation.LogMute, "moderation.log_unmute": c.Moderation.LogUnmute,
		"moderation.unban_restore_fail": c.Moderation.UnbanRestoreFail,
		"moderation.log_ban":            c.Moderation.LogBan, "moderation.log_unban": c.Moderation.LogUnban,
		"ref.deleted_bad_code": c.Ref.DeletedBadCode, "ref.quota_exceeded": c.Ref.QuotaExceeded,
		"admin.no_rights": c.Admin.NoRights, "admin.fail": c.Admin.Fail,
		"admin.export_fail": c.Admin.ExportFail, "admin.settings_fail": c.Admin.SettingsFail,
		"admin.settings_usage":         c.Admin.SettingsUsage,
		"admin.settings_unknown_flag":  c.Admin.SettingsUnknownFlag,
		"admin.settings_unknown_value": c.Admin.SettingsUnknownValue,
		"admin.settings_title":         c.Admin.SettingsTitle, "admin.settings_line": c.Admin.SettingsLine,
		"admin.settings_changed": c.Admin.SettingsChanged,
		"admin.enabled":          c.Admin.Enabled, "admin.disabled": c.Admin.Disabled,
		"admin.flag_welcome": c.Admin.FlagWelcome, "admin.flag_ref": c.Admin.FlagRef,
		"admin.stats_title": c.Admin.StatsTitle, "admin.stats_period": c.Admin.StatsPeriod,
		"admin.stats_users": c.Admin.StatsUsers, "admin.stats_activity": c.Admin.StatsActivity,
		"admin.stats_top_commands": c.Admin.StatsTopCommands,
		"admin.stats_moderation":   c.Admin.StatsModeration, "admin.stats_auto": c.Admin.StatsAuto,
		"admin.stats_ref":       c.Admin.StatsRef,
		"admin.refstats_title":  c.Admin.RefStatsTitle,
		"admin.refstats_period": c.Admin.RefStatsPeriod, "admin.refstats_day": c.Admin.RefStatsDay,
		"admin.refstats_top": c.Admin.RefStatsTop, "admin.refstats_empty": c.Admin.RefStatsEmpty,
		"admin.none": c.Admin.None, "admin.export_caption": c.Admin.ExportCaption,
	} {
		if strings.TrimSpace(value) == "" {
			problems = append(problems, name+" must not be empty")
		}
	}
	if len(c.Rules) == 0 {
		problems = append(problems, "rules must not be empty")
	}
	c.ruleIndex = make(map[string]int, len(c.Rules))
	for i, r := range c.Rules {
		if r.Key == "" || r.Text == "" {
			problems = append(problems, fmt.Sprintf("rules[%d]: key and text are required", i))
		}
		if _, dup := c.ruleIndex[r.Key]; dup {
			problems = append(problems, fmt.Sprintf("rules[%d]: duplicate key %q", i, r.Key))
		}
		c.ruleIndex[r.Key] = i
	}
	seen := make(map[string]bool, len(c.Commands))
	for i, cmd := range c.Commands {
		if !commandNameRE.MatchString(cmd.Name) {
			// A command name must never contain '@' or the bot username: Telegram
			// clients append the username themselves when showing the menu.
			problems = append(problems, fmt.Sprintf("commands[%d]: invalid name %q", i, cmd.Name))
		}
		if strings.TrimSpace(cmd.Description) == "" {
			problems = append(problems, fmt.Sprintf("commands[%d]: description is required", i))
		}
		if seen[cmd.Name] {
			problems = append(problems, fmt.Sprintf("commands[%d]: duplicate name %q", i, cmd.Name))
		}
		seen[cmd.Name] = true
	}
	if len(problems) > 0 {
		return fmt.Errorf("content: invalid values:\n  - %s", strings.Join(problems, "\n  - "))
	}
	return nil
}

// Rule returns the text of rule key and whether it exists.
func (c *Content) Rule(key string) (string, bool) {
	if i, ok := c.ruleIndex[key]; ok {
		return c.Rules[i].Text, true
	}
	for _, r := range c.Rules {
		if r.Key == key {
			return r.Text, true
		}
	}
	return "", false
}

// RuleKeys returns keys in their configured display order.
func (c *Content) RuleKeys() []string {
	keys := make([]string, 0, len(c.Rules))
	for _, r := range c.Rules {
		keys = append(keys, r.Key)
	}
	return keys
}
