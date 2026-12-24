package policy

import (
	"fmt"
	"path/filepath"
	"strings"

	"brave-setup/internal/state"
)

type ApplyOptions struct {
	DryRun     bool
	PolicyFile string
	Channels   []string
	Persist    string // "on", "off", or ""
}

type VerifyResult struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"` // "PASS", "FAIL", "MANUAL"
	Detail  string `json:"detail"`
	Warning string `json:"warning,omitempty"`
}

// ValidatePolicyFilePath enforces safe path restrictions for --policy-file.
func ValidatePolicyFilePath(p string) (string, error) {
	if p == "" {
		return "", nil
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if strings.Contains(abs, "..") {
		return "", fmt.Errorf("invalid policy-file path %q", p)
	}
	return abs, nil
}

func PopulateDNSFromPolicies(st *state.State) {
	modeVal, hasMode := st.Policies["DnsOverHttpsMode"]
	tmplVal, hasTmpl := st.Policies["DnsOverHttpsTemplates"]
	if hasTmpl {
		if ts, ok := tmplVal.(string); ok {
			st.DnsTemplates = ts
		}
		delete(st.Policies, "DnsOverHttpsTemplates")
	}
	if hasMode {
		if ms, ok := modeVal.(string); ok {
			switch ms {
			case "automatic", "off":
				st.DnsMode = ms
			case "secure":
				if st.DnsTemplates != "" {
					st.DnsMode = "secure"
				} else {
					st.DnsMode = "secure"
				}
			default:
				st.DnsMode = ms
			}
		}
		delete(st.Policies, "DnsOverHttpsMode")
	}
}
