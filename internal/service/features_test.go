package service

import (
	"context"
	"testing"
)

func TestFeaturesFallbackAndOverride(t *testing.T) {
	settings := &fakeSettings{}
	f := NewFeatures(settings, true, false)
	ctx := context.Background()

	if on, err := f.Enabled(ctx, FeatureWelcome); err != nil || !on {
		t.Fatalf("welcome fallback = %v, %v", on, err)
	}
	if on, err := f.Enabled(ctx, FeatureRefFilter); err != nil || on {
		t.Fatalf("ref fallback = %v, %v", on, err)
	}
	if err := f.Set(ctx, FeatureRefFilter, true); err != nil {
		t.Fatal(err)
	}
	if on, err := f.Enabled(ctx, FeatureRefFilter); err != nil || !on {
		t.Fatalf("ref override = %v, %v", on, err)
	}

	states, err := f.List(ctx)
	if err != nil || len(states) != 2 || states[0].Alias != "welcome" || states[1].Alias != "ref" {
		t.Fatalf("states = %+v, %v", states, err)
	}
	if !states[0].Enabled || !states[1].Enabled {
		t.Fatalf("states = %+v", states)
	}
}

func TestFeaturesRejectUnknownKeys(t *testing.T) {
	f := NewFeatures(&fakeSettings{}, true, true)
	ctx := context.Background()
	if _, err := f.Enabled(ctx, "arbitrary.key"); err == nil {
		t.Fatal("unknown key must not be readable")
	}
	if err := f.Set(ctx, "arbitrary.key", true); err == nil {
		t.Fatal("unknown key must not be writable")
	}
	if key, ok := ParseFeature("welcome"); !ok || key != FeatureWelcome {
		t.Fatalf("ParseFeature(welcome) = %q, %v", key, ok)
	}
	if _, ok := ParseFeature("stats"); ok {
		t.Fatal("stats must not be a feature toggle")
	}
}
