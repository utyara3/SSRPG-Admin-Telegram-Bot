package service

import (
	"strconv"
	"strings"

	"ssrpgtgbot/internal/content"
	"ssrpgtgbot/internal/domain/frames"
)

// RulesLinkText is the answer to /rules.
const RulesLinkText = "Ссылка на правила"

// RuleText returns the rule body by key (e.g. "1.1").
func RuleText(key string) (string, bool) {
	text, ok := content.Rules[key]
	return text, ok
}

// AACText is the Stonescript snippet wrapped in <code> for HTML parse mode.
func AACText() string { return "<code>" + content.AAC + "</code>" }

// ManualText returns the manual link.
func ManualText() string {
	return "<a href='" + content.ManualURL + "'>Ссылка на мануал</a>"
}

// DysanText returns the guide and video links.
func DysanText() string {
	return "<a href='" + content.DysanGuideURL + "'>Гайд на Дисангелоса</a>\n" +
		"<a href='" + content.DysanVideoURL + "'>Видео прохождение</a>"
}

// LBText returns the leaderboard link.
func LBText() string {
	return "<a href='" + content.LBURL + "'>Ссылка на лидерборд</a>"
}

// FramesText converts "2m 30s 12f" into a number of frames. An empty input
// produces the old bot's "Нет текста для обработки." reply.
func FramesText(text string) string {
	if strings.TrimSpace(text) == "" {
		return "Нет текста для обработки."
	}
	return strconv.Itoa(frames.Count(text)) + " кадров"
}

// StartText handles the /start deep link "rule_<key>". The boolean reports
// whether a rule was requested and found.
func StartText(arg string) (string, bool) {
	if strings.HasPrefix(arg, "rule_") {
		key := strings.TrimPrefix(arg, "rule_")
		if text, ok := RuleText(key); ok {
			return text, true
		}
	}
	return "Привет! Используйте /rules, чтобы посмотреть правила, и /help для списка команд.", false
}

// HelpText lists the commands available at the current stage.
func HelpText() string {
	return "" +
		"<b>Команды бота</b>\n" +
		"/rules — ссылка на правила и навигация по ним\n" +
		"/aac — скрипт AAC\n" +
		"/manual — мануал по Stonescript\n" +
		"/dysan — гайд и видео прохождения\n" +
		"/lb — лидерборд\n" +
		"/frames [текст] — перевести минуты/секунды/кадры в кадры\n" +
		"/ping — проверка работоспособности"
}
