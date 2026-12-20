//go:build desktop && linux

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const autostartDesktopFile = "lanvia.desktop"

func autostartPath() (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(config, "autostart", autostartDesktopFile), nil
}

func autostartEnabled() bool {
	path, err := autostartPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

func setAutostart(enabled bool) error {
	path, err := autostartPath()
	if err != nil {
		return err
	}
	if !enabled {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	content := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Lanvia
Comment=Lanvia 私有网络
Exec=%s
Terminal=false
X-GNOME-Autostart-enabled=true
`, desktopExecEscape(executable))
	return os.WriteFile(path, []byte(content), 0644)
}

func desktopExecEscape(value string) string {
	result := ""
	for _, character := range value {
		switch character {
		case '\\', ' ', '\t', '\n', '\r':
			result += "\\" + string(character)
		case '"', '\'', '`', '$':
			result += "\\" + string(character)
		default:
			result += string(character)
		}
	}
	return result
}
