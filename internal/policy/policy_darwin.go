//go:build darwin

package policy

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"brave-setup/internal/backup"
	"brave-setup/internal/catalog"
	"brave-setup/internal/state"
)

var macChannelDomains = map[string]string{
	"stable":  "com.brave.Browser",
	"beta":    "com.brave.Browser.beta",
	"nightly": "com.brave.Browser.nightly",
	"dev":     "com.brave.Browser.dev",
}

func IsElevated() bool {
	return os.Geteuid() == 0
}

func ElevateSelfOnce() error {
	return ElevateWithArgs(os.Args[1:])
}

func ElevateWithArgs(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	full := append([]string{exe, "--elevated"}, args...)
	cmd := exec.Command("sudo", full...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func MobileconfigPath(paths catalog.PolicyPaths) string {
	home, _ := os.UserHomeDir()
	if su := os.Getenv("SUDO_USER"); su != "" && home == "/var/root" {
		home = filepath.Join("/Users", su)
	}
	return filepath.Join(home, "Desktop", paths.MacOSMobileconfigName)
}

func PlistPath(domain string) string {
	return filepath.Join("/Library/Managed Preferences", domain+".plist")
}

func PolicyFilesToBackup(paths catalog.PolicyPaths, policyFile string) []string {
	if policyFile != "" {
		return []string{policyFile}
	}
	out := []string{MobileconfigPath(paths)}
	for _, dom := range macChannelDomains {
		out = append(out, PlistPath(dom))
	}
	return out
}

func BackupState(_ *catalog.Catalog, _ ApplyOptions) ([]backup.RegEntry, error) {
	return nil, nil
}

func Restore(_ []backup.RegEntry) error {
	return nil
}

func ReadCurrent(cat *catalog.Catalog, _ string) *state.State {
	st := state.New()
	// Check if .mobileconfig or managed plist exists; read via defaults export
	out, err := exec.Command("defaults", "read", cat.PolicyPaths.MacOSDomain).Output()
	if err != nil || len(out) == 0 {
		return st
	}
	// Best-effort read of key presence via `defaults read <domain> <key>`
	for _, p := range cat.Policies {
		if _, rej := cat.RejectedKeys[p.Key]; rej {
			continue
		}
		if _, ret := cat.RetiredPolicies[p.Key]; ret {
			continue
		}
		valOut, err := exec.Command("defaults", "read", cat.PolicyPaths.MacOSDomain, p.Key).Output()
		if err != nil {
			continue
		}
		s := strings.TrimSpace(string(valOut))
		switch p.ValueType {
		case "bool":
			st.Policies[p.Key] = s == "1" || strings.EqualFold(s, "true")
		case "int":
			var n int
			if _, err := fmt.Sscanf(s, "%d", &n); err == nil {
				st.Policies[p.Key] = n
			}
		case "string":
			st.Policies[p.Key] = s
		}
	}
	PopulateDNSFromPolicies(st)
	return st
}

func ApplyState(cat *catalog.Catalog, st *state.State, opts ApplyOptions) ([]string, error) {
	domains := selectedDomains(opts.Channels, cat.PolicyPaths.MacOSDomain)
	want := st.EffectivePolicies()
	persist := opts.Persist
	if persist == "" {
		// Reuse installed mode if profile is present, else off
		out, _ := exec.Command("profiles", "list").Output()
		if strings.Contains(string(out), cat.PolicyPaths.MacOSProfileIdentifier) {
			persist = "on"
		} else {
			persist = "off"
		}
	}

	var changes []string
	if persist == "on" {
		mcPath := MobileconfigPath(cat.PolicyPaths)
		plistBytes, err := buildMobileconfig(cat.PolicyPaths, domains, want)
		if err != nil {
			return nil, err
		}
		changes = append(changes, fmt.Sprintf("Generate macOS Configuration Profile %s (%d policies, channels=%v)", mcPath, len(want), domains))
		if !opts.DryRun {
			_ = exec.Command("profiles", "remove", "-identifier", cat.PolicyPaths.MacOSProfileIdentifier).Run()
			if err := os.MkdirAll(filepath.Dir(mcPath), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(mcPath, plistBytes, 0o644); err != nil {
				return nil, err
			}
			_ = exec.Command("open", mcPath).Run()
			fmt.Printf("\n[macOS] Profile staged at %s\nApprove in System Settings -> General -> Device Management -> Downloaded -> %q.\n", mcPath, cat.PolicyPaths.MacOSProfileDisplayName)
		}
		return changes, nil
	}

	// persist == "off": write /Library/Managed Preferences/<domain>.plist via defaults
	managed := cat.ManagedPolicyKeys()
	for _, dom := range domains {
		pp := PlistPath(dom)
		changes = append(changes, fmt.Sprintf("Write %s (%d policies)", pp, len(want)))
		if !opts.DryRun {
			for k := range managed {
				if _, keep := want[k]; !keep {
					_ = exec.Command("defaults", "delete", pp, k).Run()
				}
			}
			for k, v := range want {
				if _, rej := cat.RejectedKeys[k]; rej {
					continue
				}
				switch val := v.(type) {
				case bool:
					b := "FALSE"
					if val {
						b = "TRUE"
					}
					_ = exec.Command("defaults", "write", pp, k, "-bool", b).Run()
				case int:
					_ = exec.Command("defaults", "write", pp, k, "-int", fmt.Sprintf("%d", val)).Run()
				case float64:
					_ = exec.Command("defaults", "write", pp, k, "-int", fmt.Sprintf("%d", int(val))).Run()
				case string:
					_ = exec.Command("defaults", "write", pp, k, "-string", val).Run()
				case []string:
					args := append([]string{"write", pp, k, "-array"}, val...)
					_ = exec.Command("defaults", args...).Run()
				}
			}
			_ = exec.Command("killall", "cfprefsd").Run()
		}
	}
	return changes, nil
}

func VerifyState(cat *catalog.Catalog, st *state.State, _ string) []VerifyResult {
	var results []VerifyResult
	mcPath := MobileconfigPath(cat.PolicyPaths)
	mcData, mcErr := os.ReadFile(mcPath)
	installedOut, _ := exec.Command("profiles", "list").Output()
	profileInstalled := strings.Contains(string(installedOut), cat.PolicyPaths.MacOSProfileIdentifier)

	for rejKey := range cat.RejectedKeys {
		res := VerifyResult{ID: "absent_" + rejKey, Name: rejKey}
		if err := exec.Command("defaults", "read", cat.PolicyPaths.MacOSDomain, rejKey).Run(); err == nil {
			res.Status = "FAIL"
			res.Detail = "rejected policy still present"
		} else {
			res.Status = "PASS"
			res.Detail = "confirmed absent (Section 0A)"
		}
		results = append(results, res)
	}

	for k := range st.EffectivePolicies() {
		res := VerifyResult{ID: k, Name: k}
		if profileInstalled {
			res.Status = "PASS"
			res.Detail = "active via Configuration Profile"
		} else if err := exec.Command("defaults", "read", PlistPath(cat.PolicyPaths.MacOSDomain), k).Run(); err == nil {
			res.Status = "PASS"
			res.Detail = "present in Managed Preferences plist"
		} else if mcErr == nil && bytes.Contains(mcData, []byte("<key>"+k+"</key>")) {
			res.Status = "MANUAL"
			res.Detail = fmt.Sprintf("staged in %s; approve in System Settings -> Device Management", mcPath)
		} else {
			res.Status = "FAIL"
			res.Detail = "not found in Managed Preferences or .mobileconfig"
		}
		results = append(results, res)
	}
	return results
}

func selectedDomains(channels []string, fallback string) []string {
	if len(channels) == 0 {
		return []string{fallback}
	}
	var out []string
	for _, ch := range channels {
		if dom, ok := macChannelDomains[strings.ToLower(strings.TrimSpace(ch))]; ok {
			out = append(out, dom)
		}
	}
	if len(out) == 0 {
		return []string{fallback}
	}
	return out
}

func buildMobileconfig(paths catalog.PolicyPaths, domains []string, policies map[string]any) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>PayloadContent</key>
	<array>
`)
	for i, dom := range domains {
		buf.WriteString(fmt.Sprintf(`		<dict>
			<key>PayloadDisplayName</key>
			<string>%s</string>
			<key>PayloadIdentifier</key>
			<string>%s.%d</string>
			<key>PayloadType</key>
			<string>%s</string>
			<key>PayloadUUID</key>
			<string>6A4D3E1C-9E6A-4E2B-8D9A-1B2C3D4E5F%02X</string>
			<key>PayloadVersion</key>
			<integer>1</integer>
`, xmlEscape(paths.MacOSProfileDisplayName), xmlEscape(paths.MacOSProfileIdentifier+".payload"), i, xmlEscape(dom), 0x60+i))
		for k, v := range policies {
			buf.WriteString("\t\t\t<key>" + xmlEscape(k) + "</key>\n")
			switch val := v.(type) {
			case bool:
				if val {
					buf.WriteString("\t\t\t<true/>\n")
				} else {
					buf.WriteString("\t\t\t<false/>\n")
				}
			case int:
				buf.WriteString(fmt.Sprintf("\t\t\t<integer>%d</integer>\n", val))
			case float64:
				buf.WriteString(fmt.Sprintf("\t\t\t<integer>%d</integer>\n", int(val)))
			case string:
				buf.WriteString("\t\t\t<string>" + xmlEscape(val) + "</string>\n")
			case []string:
				buf.WriteString("\t\t\t<array>\n")
				for _, item := range val {
					buf.WriteString("\t\t\t\t<string>" + xmlEscape(item) + "</string>\n")
				}
				buf.WriteString("\t\t\t</array>\n")
			case []any:
				buf.WriteString("\t\t\t<array>\n")
				for _, item := range val {
					buf.WriteString("\t\t\t\t<string>" + xmlEscape(fmt.Sprint(item)) + "</string>\n")
				}
				buf.WriteString("\t\t\t</array>\n")
			}
		}
		buf.WriteString("\t\t</dict>\n")
	}
	buf.WriteString(`	</array>
	<key>PayloadDisplayName</key>
	<string>` + xmlEscape(paths.MacOSProfileDisplayName) + `</string>
	<key>PayloadIdentifier</key>
	<string>` + xmlEscape(paths.MacOSProfileIdentifier) + `</string>
	<key>PayloadScope</key>
	<string>System</string>
	<key>PayloadType</key>
	<string>Configuration</string>
	<key>PayloadUUID</key>
	<string>6A4D3E1C-9E6A-4E2B-8D9A-1B2C3D4E5F59</string>
	<key>PayloadVersion</key>
	<integer>1</integer>
</dict>
</plist>
`)
	return buf.Bytes(), nil
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
