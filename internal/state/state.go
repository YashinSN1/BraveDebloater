package state

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf16"

	"brave-setup/internal/catalog"
)

type State struct {
	Policies     map[string]any  `json:"Features"`
	Preferences  map[string]bool `json:"Preferences,omitempty"`
	DnsMode      string          `json:"DnsMode,omitempty"`
	DnsTemplates string          `json:"DnsTemplates,omitempty"`
	NextDNSID    string          `json:"-"`
	MySetupLock  bool            `json:"-"`
}

type Change struct {
	Kind string `json:"kind"` // "policy" or "preference"
	Key  string `json:"key"`
	Old  string `json:"old"`
	New  string `json:"new"`
}

func New() *State {
	return &State{
		Policies:    map[string]any{},
		Preferences: map[string]bool{},
		DnsMode:     "unmanaged",
	}
}

func (s *State) Clone() *State {
	cp := New()
	for k, v := range s.Policies {
		cp.Policies[k] = v
	}
	for k, v := range s.Preferences {
		cp.Preferences[k] = v
	}
	cp.DnsMode = s.DnsMode
	cp.DnsTemplates = s.DnsTemplates
	cp.NextDNSID = s.NextDNSID
	cp.MySetupLock = s.MySetupLock
	return cp
}

func (s *State) Reset() {
	s.Policies = map[string]any{}
	s.Preferences = map[string]bool{}
	s.DnsMode = "unmanaged"
	s.DnsTemplates = ""
	s.NextDNSID = ""
	s.MySetupLock = false
}

func (s *State) IsPolicyItemActive(item *catalog.PolicyItem) bool {
	cur, ok := s.Policies[item.Key]
	if !ok {
		return false
	}
	if item.Control == "select" {
		return true
	}
	return ValuesEqual(cur, item.Value)
}

func (s *State) TogglePolicy(cat *catalog.Catalog, item *catalog.PolicyItem) (string, error) {
	if s.MySetupLock && item.BlockedInMySetup {
		return "", fmt.Errorf("%s (%s) is blocked while My Setup is active", item.Title, item.Key)
	}
	if s.IsPolicyItemActive(item) {
		delete(s.Policies, item.Key)
		return "", nil
	}
	// Clear mutually exclusive items in the same group
	if item.Group != "" {
		for _, other := range cat.Policies {
			if other.Group == item.Group && other.ID != item.ID {
				delete(s.Policies, other.Key)
			}
		}
	}
	// Special conflict: ExtensionInstallBlocklist vs ExtensionInstallForcelist
	if item.Key == "ExtensionInstallBlocklist" {
		delete(s.Policies, "ExtensionInstallForcelist")
	} else if item.Key == "ExtensionInstallForcelist" {
		delete(s.Policies, "ExtensionInstallBlocklist")
	}
	s.Policies[item.Key] = item.Value
	return item.Warning, nil
}

func (s *State) SetSelectPolicy(item *catalog.PolicyItem, val any) {
	if val == nil {
		delete(s.Policies, item.Key)
		return
	}
	s.Policies[item.Key] = val
}

func (s *State) LoadPreset(cat *catalog.Catalog, preset *catalog.Preset, confirmSessionOverride bool) ([]string, error) {
	var warnings []string
	hadSessionKeep := ValuesEqual(s.Policies["RestoreOnStartup"], 1)

	if preset.Name != "My Setup" && hadSessionKeep && !confirmSessionOverride {
		// Section 0A: no preset may override RestoreOnStartup=1 unless explicitly confirmed
		warnings = append(warnings, "Preserved RestoreOnStartup=1 (Continue where you left off) per session protection rule.")
	}

	s.Policies = map[string]any{}
	s.Preferences = map[string]bool{}
	s.DnsMode = "unmanaged"
	s.DnsTemplates = ""
	s.MySetupLock = preset.Name == "My Setup"

	for k, v := range preset.Features {
		if _, rejected := cat.RejectedKeys[k]; rejected {
			warnings = append(warnings, fmt.Sprintf("Skipped %s: %s", k, cat.RejectedKeys[k]))
			continue
		}
		s.Policies[k] = v
	}
	if preset.Name != "My Setup" && hadSessionKeep && !confirmSessionOverride {
		s.Policies["RestoreOnStartup"] = 1
	}
	for _, pid := range preset.Preferences {
		s.Preferences[pid] = true
	}
	if preset.DnsMode != "" {
		s.DnsMode = preset.DnsMode
	}
	if preset.DnsTemplates != "" {
		s.DnsTemplates = preset.DnsTemplates
	}
	return warnings, nil
}

func (s *State) ValidateDNS() error {
	if s.NextDNSID != "" {
		s.DnsMode = "secure"
		s.DnsTemplates = "https://dns.nextdns.io/" + s.NextDNSID
	}
	if (s.DnsMode == "secure" || s.DnsMode == "custom") && strings.TrimSpace(s.DnsTemplates) == "" {
		return fmt.Errorf("DNS mode %q requires a DoH template URL (use --doh-templates or --nextdns)", s.DnsMode)
	}
	if HasUnsafeControlChars(s.DnsTemplates) {
		return fmt.Errorf("DoH template contains unsafe control or bidi characters")
	}
	return nil
}

func (s *State) EffectivePolicies() map[string]any {
	out := map[string]any{}
	for k, v := range s.Policies {
		out[k] = v
	}
	switch s.DnsMode {
	case "", "unmanaged":
		// write nothing
	case "automatic", "off":
		out["DnsOverHttpsMode"] = s.DnsMode
		if strings.TrimSpace(s.DnsTemplates) != "" {
			out["DnsOverHttpsTemplates"] = strings.TrimSpace(s.DnsTemplates)
		}
	case "secure", "custom":
		out["DnsOverHttpsMode"] = "secure"
		if strings.TrimSpace(s.DnsTemplates) != "" {
			out["DnsOverHttpsTemplates"] = strings.TrimSpace(s.DnsTemplates)
		}
	}
	return out
}

func HasUnsafeControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return true
		}
	}
	return false
}

// DecodeJSONBytes handles UTF-8 (with or without BOM) and UTF-16LE/BE (SlimBrave.ps1 exports).
func DecodeJSONBytes(raw []byte) ([]byte, error) {
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		return decodeUTF16(raw[2:], true), nil
	}
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		return decodeUTF16(raw[2:], false), nil
	}
	if bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		raw = raw[3:]
	}
	return raw, nil
}

func decodeUTF16(b []byte, littleEndian bool) []byte {
	u16 := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		if littleEndian {
			u16 = append(u16, uint16(b[i])|uint16(b[i+1])<<8)
		} else {
			u16 = append(u16, uint16(b[i])<<8|uint16(b[i+1]))
		}
	}
	return []byte(string(utf16.Decode(u16)))
}

type exportPayload struct {
	Features     map[string]any `json:"Features"`
	Preferences  []string       `json:"Preferences,omitempty"`
	DnsMode      string         `json:"DnsMode,omitempty"`
	DnsTemplates string         `json:"DnsTemplates,omitempty"`
}

func (s *State) ExportJSON() ([]byte, error) {
	p := exportPayload{
		Features: s.Policies,
	}
	for id, on := range s.Preferences {
		if on {
			p.Preferences = append(p.Preferences, id)
		}
	}
	if s.DnsMode != "" && s.DnsMode != "unmanaged" {
		p.DnsMode = s.DnsMode
		if (s.DnsMode == "secure" || s.DnsMode == "custom" || s.DnsMode == "automatic") && s.DnsTemplates != "" {
			p.DnsTemplates = s.DnsTemplates
		}
	}
	return json.MarshalIndent(p, "", "  ")
}

func (s *State) ImportJSON(cat *catalog.Catalog, raw []byte) (skipped []string, warnings []string, err error) {
	clean, err := DecodeJSONBytes(raw)
	if err != nil {
		return nil, nil, err
	}
	var p exportPayload
	if err := json.Unmarshal(clean, &p); err != nil {
		return nil, nil, fmt.Errorf("invalid import JSON: %w", err)
	}
	if HasUnsafeControlChars(p.DnsTemplates) {
		return nil, nil, fmt.Errorf("refusing import: DnsTemplates contains control or bidi characters")
	}

	s.Reset()
	knownKeys := cat.ManagedPolicyKeys()

	for k, v := range p.Features {
		if reason, rej := cat.RejectedKeys[k]; rej {
			skipped = append(skipped, fmt.Sprintf("%s (%s)", k, reason))
			continue
		}
		if !knownKeys[k] {
			skipped = append(skipped, fmt.Sprintf("%s (unknown policy)", k))
			continue
		}
		// Check platform support
		supported := false
		for _, item := range cat.Policies {
			if item.Key == k {
				if item.SupportsCurrentOS() {
					supported = true
				}
			}
		}
		if !supported && k != "DnsOverHttpsMode" && k != "DnsOverHttpsTemplates" {
			// Platform-limited key skipped silently per SlimBrave-Neo design
			continue
		}
		// Validate select values
		validSelect := true
		for _, item := range cat.Policies {
			if item.Key == k && item.Control == "select" {
				found := false
				for _, opt := range item.Options {
					if opt.Value != nil && ValuesEqual(opt.Value, v) {
						found = true
						break
					}
				}
				if !found {
					validSelect = false
					skipped = append(skipped, fmt.Sprintf("%s=%v (unsupported value)", k, v))
				}
				break
			}
		}
		if !validSelect {
			continue
		}
		s.Policies[k] = v
	}

	// Mutual exclusion check: ExtensionInstallBlocklist vs ExtensionInstallForcelist
	if _, hasBlock := s.Policies["ExtensionInstallBlocklist"]; hasBlock {
		if _, hasForce := s.Policies["ExtensionInstallForcelist"]; hasForce {
			delete(s.Policies, "ExtensionInstallBlocklist")
			warnings = append(warnings, "Removed ExtensionInstallBlocklist because ExtensionInstallForcelist (Proton Pass) is active.")
		}
	}

	for _, pid := range p.Preferences {
		s.Preferences[pid] = true
	}
	if p.DnsMode != "" {
		s.DnsMode = p.DnsMode
	}
	if p.DnsTemplates != "" {
		s.DnsTemplates = p.DnsTemplates
	}
	return skipped, warnings, nil
}

func (s *State) Diff(cat *catalog.Catalog, current *State) []Change {
	var changes []Change
	wantPol := s.EffectivePolicies()
	curPol := current.EffectivePolicies()

	seen := map[string]bool{}
	for k, wv := range wantPol {
		seen[k] = true
		cv, ok := curPol[k]
		if !ok || !ValuesEqual(cv, wv) {
			oldStr := "(unmanaged)"
			if ok {
				oldStr = fmt.Sprintf("%v", cv)
			}
			changes = append(changes, Change{Kind: "policy", Key: k, Old: oldStr, New: fmt.Sprintf("%v", wv)})
		}
	}
	for k, cv := range curPol {
		if !seen[k] {
			changes = append(changes, Change{Kind: "policy", Key: k, Old: fmt.Sprintf("%v", cv), New: "(unmanaged)"})
		}
	}
	for _, pref := range cat.Preferences {
		want := s.Preferences[pref.ID]
		cur := current.Preferences[pref.ID]
		if want && !cur {
			changes = append(changes, Change{Kind: "preference", Key: pref.Title, Old: "(default)", New: fmt.Sprintf("%v", pref.Value)})
		}
	}
	return changes
}

func ValuesEqual(a, b any) bool {
	if af, ok := toFloat(a); ok {
		if bf, ok := toFloat(b); ok {
			return af == bf
		}
	}
	return reflect.DeepEqual(a, b)
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint32:
		return float64(n), true
	default:
		return 0, false
	}
}
