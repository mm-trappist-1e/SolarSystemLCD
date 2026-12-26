package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPreferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app", "settings.json")
	check := func(want preferences) {
		t.Helper()
		got, err := loadPreferences(path)
		if err != nil || got != want {
			t.Fatalf("loadPreferences = %+v, %v; want %+v", got, err, want)
		}
	}
	defaults := defaultPreferences()
	check(defaults)
	for _, settings := range []preferences{
		{cycleBC3000, false, 180, .8},
		{cycleBC3000, false, 0, .8},
	} {
		if err := savePreferences(path, settings); err != nil {
			t.Fatal(err)
		}
		check(settings)
	}
	if err := os.WriteFile(path, []byte(`{"cycle":"unknown","ellipse":false,"trail_degrees":37,"trail_strength":9}`), 0600); err != nil {
		t.Fatal(err)
	}
	check(preferences{defaults.Cycle, false, defaults.TrailDegrees, defaults.TrailStrength})
	if err := os.WriteFile(path, []byte(`{"trail_degrees":90}`), 0600); err != nil {
		t.Fatal(err)
	}
	check(preferences{defaults.Cycle, defaults.Ellipse, 90, defaults.TrailStrength})
	if err := os.WriteFile(path, []byte(`{"ellipse":false,`), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := loadPreferences(path); err == nil || got != defaults {
		t.Fatalf("invalid JSON: got %+v, %v; want defaults and an error", got, err)
	}
}
