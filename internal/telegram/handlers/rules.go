package handlers

import (
	"context"
	"log/slog"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/content"
	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/logctx"
	"ssrpgtgbot/internal/service"
	"ssrpgtgbot/internal/telegram/keyboard"
)

// Rules answers /rules with the link and the rules keyboard.
func Rules(sender service.Sender, texts *service.Texts, c *content.Content) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		reply(ctx, sender, messageOf(u), texts.RulesLink(), keyboard.Rules(c))
	}
}

// RuleCallback handles callback_data="rule:<key>" by editing the message in place.
func RuleCallback(sender service.Sender, texts *service.Texts, c *content.Content) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		cq := u.CallbackQuery
		if cq == nil {
			return
		}
		key := strings.TrimPrefix(cq.Data, "rule:")
		text, ok := texts.Rule(key)
		if !ok {
			_ = sender.AnswerCallback(ctx, cq.ID, texts.RuleNotFound())
			return
		}
		msg := callbackMessage(cq)
		if msg == nil {
			_ = sender.AnswerCallback(ctx, cq.ID, "")
			return
		}
		if err := sender.Edit(ctx, msg.Chat.ID, msg.ID, text, keyboard.RuleNav(c)); err != nil {
			logctx.From(ctx).Error("rule callback: edit failed", slog.Any("err", err))
		}
		_ = sender.AnswerCallback(ctx, cq.ID, "")
	}
}

// RulesListCallback returns to the "Ссылка на правила" message.
func RulesListCallback(sender service.Sender, texts *service.Texts, c *content.Content) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		cq := u.CallbackQuery
		if cq == nil {
			return
		}
		msg := callbackMessage(cq)
		if msg == nil {
			return
		}
		if err := sender.Edit(ctx, msg.Chat.ID, msg.ID, texts.RulesLink(), keyboard.Rules(c)); err != nil {
			logctx.From(ctx).Error("rules list callback: edit failed", slog.Any("err", err))
		}
		_ = sender.AnswerCallback(ctx, cq.ID, "")
	}
}

// Start handles /start and the deep link /start rule_<key>.
func Start(sender service.Sender, texts *service.Texts, c *content.Content) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil {
			return
		}
		text, isRule := texts.Start(commandArg(msg.Text))
		var kb *domain.InlineKeyboard
		if isRule {
			kb = keyboard.RuleNav(c)
		}
		reply(ctx, sender, msg, text, kb)
	}
}
