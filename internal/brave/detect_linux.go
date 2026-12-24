//go:build linux

package brave

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type linuxChannelSpec struct {
	id       string
	name     string
	bins     []string
	udName   string
	isOrigin bool
}

var linuxChannels = []linuxChannelSpec{
	{"stable", "Brave Stable", []string{"brave-browser", "brave-browser-stable", "brave", "/opt/brave.com/brave/brave"}, "Brave-Browser", false},
	{"beta", "Brave Beta", []string{"brave-browser-beta", "/opt/brave.com/brave-beta/brave-beta"}, "Brave-Browser-Beta", false},
	{"nightly", "Brave Nightly", []string{"brave-browser-nightly", "/opt/brave.com/brave-nightly/brave-nightly"}, "Brave-Browser-Nightly", false},
	{"dev", "Brave Dev", []string{"brave-browser-dev", "/opt/brave.com/brave-dev/brave-dev"}, "Brave-Browser-Dev", false},
	{"origin", "Brave Origin", []string{"brave-origin", "/opt/brave-origin-bin/brave-origin", "/opt/brave.com/brave-origin/brave-origin"}, "Brave-Origin", true},
	{"origin-beta", "Brave Origin Beta", []string{"brave-origin-beta"}, "Brave-Origin-Beta", true},
	{"origin-nightly", "Brave Origin Nightly", []string{"brave-origin-nightly"}, "Brave-Origin-Nightly", true},
}

func DetectAll(userDataOverride string) []ChannelInfo {
	var found []ChannelInfo
	home, _ := os.UserHomeDir()
	if sudoUser := os.Getenv("SUDO_USER"); sudoUser != "" && home == "/root" {
		home = filepath.Join("/home", sudoUser)
	}

	for _, spec := range linuxChannels {
		var bin, kind string
		for _, cand := range spec.bins {
			if strings.HasPrefix(cand, "/") {
				if _, err := os.Stat(cand); err == nil {
					bin = cand
					kind = "system"
					break
				}
			} else if p, err := exec.LookPath(cand); err == nil {
				bin = p
				kind = "path"
				break
			}
		}
		ud := filepath.Join(home, ".config", "BraveSoftware", spec.udName)
		if userDataOverride != "" && spec.id == "stable" {
			ud = userDataOverride
		}
		if bin == "" && spec.id == "stable" {
			// Check Flatpak & Snap
			fpDir := filepath.Join(home, ".var", "app", "com.brave.Browser", "config", "BraveSoftware", "Brave-Browser")
			snapDir := filepath.Join(home, "snap", "brave", "current", ".config", "BraveSoftware", "Brave-Browser")
			if _, err := os.Stat("/var/lib/flatpak/app/com.brave.Browser"); err == nil {
				bin = "flatpak run com.brave.Browser"
				ud = fpDir
				kind = "flatpak"
			} else if _, err := os.Stat(snapDir); err == nil {
				bin = "snap run brave"
				ud = snapDir
				kind = "snap"
			}
		}
		if bin == "" {
			if _, err := os.Stat(ud); err != nil {
				continue
			}
			kind = "profile-only"
		}
		ver := "unknown"
		if bin != "" && !strings.Contains(bin, " ") {
			if out, err := exec.Command(bin, "--version").Output(); err == nil {
				ver = strings.TrimSpace(string(out))
			}
		}
		found = append(found, ChannelInfo{
			ID:          spec.id,
			Name:        spec.name,
			BinaryPath:  bin,
			Version:     ver,
			UserDataDir: ud,
			IsOrigin:    spec.isOrigin,
			InstallKind: kind,
		})
	}
	return found
}

func Detect(userDataOverride string) (*ChannelInfo, error) {
	all := DetectAll(userDataOverride)
	if len(all) == 0 {
		return nil, fmt.Errorf("Brave browser not found")
	}
	return &all[0], nil
}

func IsRunning() (bool, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		comm, err := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
		if err != nil {
			continue
		}
		name := strings.TrimSpace(string(comm))
		if name == "brave" || name == "brave-browser" || name == "brave-origin" {
			return true, nil
		}
	}
	return false, nil
}
