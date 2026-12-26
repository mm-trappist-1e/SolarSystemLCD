package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

const (
	cycleJ2000  = "j2000"
	cycleBC3000 = "bc3000"
)

var lcdTrailLengths = [...]int{0, 90, 180, 270, 360}
var lcdTrailStrengths = [...]float64{.2, .4, .6, .8, 1}

type preferences struct {
	Cycle         string  `json:"cycle"`
	Ellipse       bool    `json:"ellipse"`
	TrailDegrees  int     `json:"trail_degrees"`
	TrailStrength float64 `json:"trail_strength"`
}

func defaultPreferences() preferences {
	return preferences{cycleJ2000, true, defaultTrail.degrees, defaultTrail.strength}
}

func loadPreferences(path string) (preferences, error) {
	defaults := defaultPreferences()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	settings := defaults
	if err := json.Unmarshal(data, &settings); err != nil {
		return defaults, err
	}
	if settings.Cycle != cycleJ2000 && settings.Cycle != cycleBC3000 {
		settings.Cycle = defaults.Cycle
	}
	if !slices.Contains(lcdTrailLengths[:], settings.TrailDegrees) {
		settings.TrailDegrees = defaults.TrailDegrees
	}
	if !slices.Contains(lcdTrailStrengths[:], settings.TrailStrength) {
		settings.TrailStrength = defaults.TrailStrength
	}
	return settings, nil
}

func savePreferences(path string, settings preferences) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	// Finish writing before replacing the previous settings file.
	encoder := json.NewEncoder(f)
	encoder.SetIndent("", "  ")
	writeErr := encoder.Encode(settings)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
