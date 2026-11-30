// Package config loads environment variables (optionally from a .env file in
// the current working directory), applies defaults and validates the result.
package config

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

// Config is the full runtime configuration of the bot.
type Config struct {
	// Required.
	BotToken        string  `env:"BOT_TOKEN,required"`
	AdminIDsRaw     string  `env:"ADMIN_IDS,required"`
	AdminIDs        []int64 `env:"-"`
	AdminChatID     int64   `env:"ADMIN_CHAT_ID,required"`
	ChatID          int64   `env:"CHAT_ID,required"`
	LogThreadID     int     `env:"LOG_THREAD_ID,required"`
	PlateauThreadID int     `env:"PLATEAU_THREAD_ID,required"`
	RefThreadID     int     `env:"REF_THREAD_ID,required"`

	// Optional, with defaults.
	DBDSN             string `env:"DB_DSN" envDefault:"file:data/bot.db"`
	ContentFile       string `env:"CONTENT_FILE" envDefault:"configs/content.yml"`
	LogLevel          string `env:"LOG_LEVEL" envDefault:"info"`
	LogFile           string `env:"LOG_FILE" envDefault:"logs/bot.log"`
	TZ                string `env:"TZ" envDefault:"Europe/Moscow"`
	RefCodePattern    string `env:"REF_CODE_PATTERN" envDefault:"[A-Za-z0-9]{4}"`
	RefTextPerDay     int    `env:"REF_TEXT_PER_DAY" envDefault:"1"`
	RefPhotoPerDay    int    `env:"REF_PHOTO_PER_DAY" envDefault:"1"`
	RefDedupEnabled   bool   `env:"REF_DEDUP_ENABLED" envDefault:"false"`
	RefDedupWindowHrs int    `env:"REF_DEDUP_WINDOW_HOURS" envDefault:"24"`
	FeatureWelcome    bool   `env:"FEATURE_WELCOME" envDefault:"true"`
	FeatureRefFilter  bool   `env:"FEATURE_REF_FILTER" envDefault:"true"`
	MetricsEnabled    bool   `env:"METRICS_ENABLED" envDefault:"false"`
	MetricsAddr       string `env:"METRICS_ADDR" envDefault:":9090"`

	location *time.Location
	refCode  *regexp.Regexp
}

// Load reads .env from the current working directory (if present), parses the
// environment and validates all values. Required-variable errors are returned
// as a single aggregated error listing every missing/invalid variable.
func Load() (*Config, error) {
	// Keep the old bot's CWD .env behaviour, and also accept the repository's
	// configs/.env (used by docker-compose). godotenv never overwrites variables
	// already present in the environment, so explicit env vars still win.
	_ = godotenv.Load()
	_ = godotenv.Load("configs/.env")

	cfg := &Config{}
	if err := env.Parse(cfg); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Validate performs semantic checks that cannot be expressed with env tags.
// All problems are collected into one error.
func (c *Config) Validate() error {
	var problems []string

	// The old bot split ADMIN_IDS on commas and parsed each part as int;
	// caarlos0/env does not trim slice elements, so do it here.
	c.AdminIDs = nil
	for _, part := range strings.Split(c.AdminIDsRaw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			problems = append(problems, fmt.Sprintf("ADMIN_IDS: %q: %v", part, err))
			continue
		}
		c.AdminIDs = append(c.AdminIDs, id)
	}

	loc, err := time.LoadLocation(c.TZ)
	if err != nil {
		problems = append(problems, fmt.Sprintf("TZ %q: %v", c.TZ, err))
	}
	re, err := regexp.Compile(c.RefCodePattern)
	if err != nil {
		problems = append(problems, fmt.Sprintf("REF_CODE_PATTERN %q: %v", c.RefCodePattern, err))
	}
	for _, v := range []struct {
		name string
		n    int
	}{
		{"REF_TEXT_PER_DAY", c.RefTextPerDay},
		{"REF_PHOTO_PER_DAY", c.RefPhotoPerDay},
		{"REF_DEDUP_WINDOW_HOURS", c.RefDedupWindowHrs},
	} {
		if v.n < 0 {
			problems = append(problems, fmt.Sprintf("%s must be >= 0, got %d", v.name, v.n))
		}
	}
	// caarlos0/env treats an empty string as "set", so check required strings
	// here to get one error list instead of failing on first use.
	if strings.TrimSpace(c.BotToken) == "" {
		problems = append(problems, "BOT_TOKEN must not be empty")
	}
	if len(c.AdminIDs) == 0 {
		problems = append(problems, "ADMIN_IDS must not be empty")
	}
	for _, pair := range []struct {
		name string
		id   int64
	}{
		{"ADMIN_CHAT_ID", c.AdminChatID},
		{"CHAT_ID", c.ChatID},
	} {
		if pair.id == 0 {
			problems = append(problems, fmt.Sprintf("%s must not be 0", pair.name))
		}
	}
	for _, pair := range []struct {
		name string
		id   int
	}{
		{"LOG_THREAD_ID", c.LogThreadID},
		{"PLATEAU_THREAD_ID", c.PlateauThreadID},
		{"REF_THREAD_ID", c.RefThreadID},
	} {
		if pair.id == 0 {
			problems = append(problems, fmt.Sprintf("%s must not be 0", pair.name))
		}
	}
	for i, id := range c.AdminIDs {
		if id == 0 {
			problems = append(problems, fmt.Sprintf("ADMIN_IDS[%d] must not be 0", i))
		}
	}

	if len(problems) > 0 {
		return fmt.Errorf("config: invalid values:\n  - %s", strings.Join(problems, "\n  - "))
	}

	c.location = loc
	c.refCode = re
	return nil
}

// Location returns the configured IANA time zone.
func (c *Config) Location() *time.Location {
	if c.location == nil {
		return time.UTC
	}
	return c.location
}

// RefCode returns the compiled referral-code pattern.
func (c *Config) RefCode() *regexp.Regexp {
	return c.refCode
}

// IsAdmin reports whether the given user id is in ADMIN_IDS.
func (c *Config) IsAdmin(userID int64) bool {
	for _, id := range c.AdminIDs {
		if id == userID {
			return true
		}
	}
	return false
}

// ErrNoConfig is returned when Load cannot produce a usable configuration.
var ErrNoConfig = errors.New("invalid configuration")
