package main

// The choices made on the Settings page.

import (
	"encoding/json"
	"os"
)

const settingsFile = "settings.json"

// settings is kept in the library folder. Its zero value is the default.
type settings struct {
	NoAutoCheck bool `json:"no_auto_check,omitempty"`
	Prereleases bool `json:"prereleases,omitempty"`
	NoIndex     bool `json:"no_search_index,omitempty"`
	// UpdateButton lets ReadyShelf replace itself when asked. Only the
	// computer running it can turn it on.
	UpdateButton bool `json:"update_button,omitempty"`
}

// loadSettings gives the defaults if nothing has been saved or it is unreadable.
func (a *App) loadSettings() settings {
	var s settings
	data, err := os.ReadFile(a.path(settingsFile))
	if err != nil || json.Unmarshal(data, &s) != nil {
		return settings{}
	}
	return s
}

func (a *App) saveSettings(s settings) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a.dir, 0o755); err != nil {
		return err
	}
	tmp := a.path(settingsFile) + ".tmp"
	if err := writeSynced(tmp, append(data, '\n')); err != nil {
		return err
	}
	return os.Rename(tmp, a.path(settingsFile))
}
