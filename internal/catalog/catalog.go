package catalog

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

type PolicyPaths struct {
	WindowsRegistryKey      string `json:"windows_registry_key"`
	LinuxManagedFile        string `json:"linux_managed_file"`
	MacOSDomain             string `json:"macos_domain"`
	MacOSMobileconfigName   string `json:"macos_mobileconfig_name"`
	MacOSProfileIdentifier  string `json:"macos_profile_identifier"`
	MacOSProfileDisplayName string `json:"macos_profile_display_name"`
}

type Category struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type SelectOption struct {
	Label string `json:"label"`
	Value any    `json:"value"`
}

type PolicyItem struct {
	ID               string         `json:"id"`
	Category         string         `json:"category"`
	Kind             string         `json:"kind"`
	Control          string         `json:"control"` // "toggle" or "select"
	Title            string         `json:"title"`
	Description      string         `json:"description"`
	Key              string         `json:"key"`
	ValueType        string         `json:"value_type"` // "bool", "int", "string", "string_list"
	Value            any            `json:"value,omitempty"`
	Options          []SelectOption `json:"options,omitempty"`
	Platforms        []string       `json:"platforms"`
	OriginInert      bool           `json:"origin_inert"`
	Group            string         `json:"group,omitempty"`
	Warning          string         `json:"warning,omitempty"`
	BlockedInMySetup bool           `json:"blocked_in_my_setup,omitempty"`
	SessionProtected bool           `json:"session_protected,omitempty"`
	PlatformNote     string         `json:"platform_note,omitempty"`
}

type PreferenceItem struct {
	ID          string   `json:"id"`
	Category    string   `json:"category"`
	Kind        string   `json:"kind"`
	Control     string   `json:"control"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	File        string   `json:"file"`
	Path        []string `json:"path"`
	Value       any      `json:"value"`
}

type ManualStep struct {
	ID          string `json:"id"`
	Category    string `json:"category"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

type Preset struct {
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	Features     map[string]any `json:"Features"`
	Preferences  []string       `json:"Preferences,omitempty"`
	DnsMode      string         `json:"DnsMode,omitempty"`
	DnsTemplates string         `json:"DnsTemplates,omitempty"`
}

type Catalog struct {
	SchemaVersion      int               `json:"schema_version"`
	SlimBraveNeoCommit string            `json:"slimbrave_neo_commit"`
	BraveVersionTested string            `json:"brave_version_tested"`
	PolicyPaths        PolicyPaths       `json:"policy_paths"`
	RetiredPolicies    map[string]any    `json:"retired_policies"`
	RejectedKeys       map[string]string `json:"rejected_keys"`
	Categories         []Category        `json:"categories"`
	Policies           []PolicyItem      `json:"policies"`
	Preferences        []PreferenceItem  `json:"preferences"`
	ManualSteps        []ManualStep      `json:"manual_steps"`
	Presets            []Preset          `json:"-"`
}

func Load(fsys fs.FS, overrideCatalogPath string) (*Catalog, error) {
	var raw []byte
	var err error
	if overrideCatalogPath != "" {
		raw, err = os.ReadFile(overrideCatalogPath)
	} else {
		raw, err = fs.ReadFile(fsys, "catalog.json")
	}
	if err != nil {
		return nil, fmt.Errorf("read catalog.json: %w", err)
	}
	var c Catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("parse catalog.json: %w", err)
	}

	entries, err := fs.ReadDir(fsys, "presets")
	if err != nil {
		return nil, fmt.Errorf("read presets dir: %w", err)
	}
	order := map[string]int{
		"My Setup":                0,
		"Maximum Privacy":         1,
		"Balanced Privacy":        2,
		"Performance Focused":     3,
		"Developer":               4,
		"Strict Parental Controls": 5,
		"Brave Origin":            6,
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		pb, err := fs.ReadFile(fsys, filepath.ToSlash(filepath.Join("presets", e.Name())))
		if err != nil {
			return nil, err
		}
		var p Preset
		if err := json.Unmarshal(pb, &p); err != nil {
			return nil, fmt.Errorf("parse preset %s: %w", e.Name(), err)
		}
		c.Presets = append(c.Presets, p)
	}
	sort.Slice(c.Presets, func(i, j int) bool {
		oi, okI := order[c.Presets[i].Name]
		oj, okJ := order[c.Presets[j].Name]
		if okI && okJ {
			return oi < oj
		}
		return c.Presets[i].Name < c.Presets[j].Name
	})
	return &c, nil
}

func (p *PolicyItem) SupportsCurrentOS() bool {
	if len(p.Platforms) == 0 {
		return true
	}
	for _, osName := range p.Platforms {
		if osName == runtime.GOOS {
			return true
		}
	}
	return false
}

func (c *Catalog) ManagedPolicyKeys() map[string]bool {
	m := map[string]bool{
		"DnsOverHttpsMode":      true,
		"DnsOverHttpsTemplates": true,
	}
	for _, p := range c.Policies {
		m[p.Key] = true
	}
	for k := range c.RetiredPolicies {
		m[k] = true
	}
	return m
}

func (c *Catalog) FindPolicyByID(id string) *PolicyItem {
	for i := range c.Policies {
		if c.Policies[i].ID == id {
			return &c.Policies[i]
		}
	}
	return nil
}

func (c *Catalog) FindPreset(name string) *Preset {
	for i := range c.Presets {
		if strings.EqualFold(c.Presets[i].Name, name) {
			return &c.Presets[i]
		}
	}
	return nil
}
