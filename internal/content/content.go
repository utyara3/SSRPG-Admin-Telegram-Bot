// Package content holds the reply texts, links and rule definitions ported
// verbatim from the retired Python bot's data/messages.py.
package content

// Links are copied verbatim from the old bot.
const (
	RulesURL      = "https://t.me/c/2463843619/64567/246560"
	PinURL        = "https://t.me/c/2463843619/1/128852"
	ManualURL     = "https://stonestoryrpg.com/ru/stonescript/manual.html"
	DysanGuideURL = "https://t.me/c/2463843619/1/325920"
	DysanVideoURL = "https://t.me/c/2463843619/1/205116"
	LBURL         = "https://t.me/c/2463843619/2958/337292"
)

// Rules are copied verbatim from the old bot (including punctuation).
var Rules = map[string]string{
	"0":   "Будьте адекватны!",
	"1.1": "Никаких оскорблений!",
	"1.2": "Без конфликтов!",
	"1.3": "Общайтесь по теме ветки!",
	"1.4": "Без спама/рекламы!",
	"1.5": "Уважайте модераторов!",
	"1.6": "Без политики!",
	"2.1": "Никакого NSFW контента!",
	"2.2": "Спойлеры к игре скрывайте под спойлером!",
	"3.1": "Код можно отправлять только раз в день!",
	"3.2": "В артах публикуются только арты по игре!",
	"3.3": "В Плато приветствуются новые участники!",
}

// RuleKeys is a stable display order for inline navigation.
var RuleKeys = []string{
	"0", "1.1", "1.2", "1.3", "1.4", "1.5", "1.6", "2.1", "2.2", "3.1", "3.2", "3.3",
}

// AAC is copied verbatim, including leading spaces in the Stonescript.
const AAC = `?item.right.state = 3
  ?totaltime % 2 = 0
    equipR triskelion
  :
    equipR dash
  equip @item.right@
?item.left.state = 3
  equipL triskelion
  equipL @item.left@`
