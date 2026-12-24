package state

import (
	"os"
	"path/filepath"
	"strings"
)

const defaultStateDir = ".local/share/lootbox"

// ExpandHome expands a leading "~" to the current user's home directory.
func ExpandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if path == "~" {
				return home
			}
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

// StatePath returns the path of the JSON state file.
//
// LOOTBOX_STATE overrides the location. Otherwise the file lives under
// $XDG_DATA_HOME/lootbox/lootbox.json, falling back to
// ~/.local/share/lootbox/lootbox.json.
func StatePath() string {
	if override := strings.TrimSpace(os.Getenv("LOOTBOX_STATE")); override != "" {
		path := ExpandHome(override)
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
		return path
	}

	home, _ := os.UserHomeDir()
	base := ""
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		base = filepath.Join(ExpandHome(xdg), "lootbox")
	} else {
		base = filepath.Join(home, defaultStateDir)
	}
	return filepath.Join(base, "lootbox.json")
}

// EnvFilePath returns the path of the generated shell env file.
//
// LOOTBOX_ENV_FILE overrides the location. Otherwise env.sh sits next to
// the state file.
func EnvFilePath(statePath string) string {
	if override := strings.TrimSpace(os.Getenv("LOOTBOX_ENV_FILE")); override != "" {
		path := ExpandHome(override)
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
		return path
	}
	if statePath == "" {
		statePath = StatePath()
	}
	abs, err := filepath.Abs(statePath)
	if err != nil {
		abs = statePath
	}
	return filepath.Join(filepath.Dir(abs), "env.sh")
}
