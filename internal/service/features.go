package service

import (
	"context"
	"fmt"

	"ssrpgtgbot/internal/domain"
)

// Canonical keys of the feature toggles stored in the settings table. Env
// variables provide the fallback; /settings overrides them at runtime.
const (
	FeatureWelcome   = "feature_welcome"
	FeatureRefFilter = "feature_ref_filter"
)

var featureFlags = []struct {
	Key   string
	Alias string
}{
	{FeatureWelcome, "welcome"},
	{FeatureRefFilter, "ref"},
}

// Features is the runtime view of the feature toggles. Writes go through the
// Settings interface (single-writer pool), reads through the same interface.
type Features struct {
	settings Settings
	defaults map[string]bool
}

func NewFeatures(s Settings, welcome, refFilter bool) *Features {
	return &Features{
		settings: s,
		defaults: map[string]bool{
			FeatureWelcome:   welcome,
			FeatureRefFilter: refFilter,
		},
	}
}

// ParseFeature maps the short name used by /settings to a settings key.
func ParseFeature(alias string) (string, bool) {
	for _, f := range featureFlags {
		if f.Alias == alias {
			return f.Key, true
		}
	}
	return "", false
}

// Enabled reports the current value of a known toggle, falling back to the
// value from the environment when the key was never written by /settings.
func (f *Features) Enabled(ctx context.Context, key string) (bool, error) {
	if _, ok := validFeature(key); !ok {
		return false, fmt.Errorf("features: unknown key %q", key)
	}
	fallback := f.defaults[key]
	if f.settings == nil {
		return fallback, nil
	}
	return f.settings.GetBool(ctx, key, fallback)
}

// Set changes a known toggle. Unknown keys are rejected so an admin command
// cannot write arbitrary rows into settings.
func (f *Features) Set(ctx context.Context, key string, value bool) error {
	if _, ok := validFeature(key); !ok {
		return fmt.Errorf("features: unknown key %q", key)
	}
	if f.settings == nil {
		return fmt.Errorf("features: settings store is not configured")
	}
	return f.settings.Set(ctx, key, value)
}

// List returns toggles in a stable order for /settings output.
func (f *Features) List(ctx context.Context) ([]domain.FlagState, error) {
	out := make([]domain.FlagState, 0, len(featureFlags))
	for _, flag := range featureFlags {
		enabled, err := f.Enabled(ctx, flag.Key)
		if err != nil {
			return nil, err
		}
		out = append(out, domain.FlagState{Key: flag.Key, Alias: flag.Alias, Enabled: enabled})
	}
	return out, nil
}

func validFeature(key string) (string, bool) {
	for _, f := range featureFlags {
		if f.Key == key {
			return f.Alias, true
		}
	}
	return "", false
}
