package tui

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"brave-setup/internal/brave"
	"brave-setup/internal/catalog"
	"brave-setup/internal/policy"
	"brave-setup/internal/runner"
	"brave-setup/internal/state"
)

type rowKind int

const (
	rowHeader rowKind = iota
	rowPolicy
	rowPref
	rowDNSMode
	rowDNSTemplate
)

type displayRow struct {
	kind     rowKind
	catID    string
	catName  string
	pol      *catalog.PolicyItem
	pref     *catalog.PreferenceItem
	disabled bool
}

type Model struct {
	cat          *catalog.Catalog
	st           *state.State
	initial      *state.State
	channels     []brave.ChannelInfo
	onlyOrigin   bool
	profileName  string
	backupDir    string
	policyFile   string
	persist      string
	channelIDs   []string

	folded       map[string]bool
	preFilterFold map[string]bool
	rows         []displayRow
	cursor       int
	scroll       int
	focusButtons bool
	btnIndex     int

	searching    bool
	searchQuery  string
	showDesc     bool
	showHelp     bool
	editingDNS   bool
	statusMsg    string

	width  int
	height int
}

var buttons = []string{"My Setup", "Re-sync", "Apply", "Reset", "Quit"}

var (
	styleHeader   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#2DD4BF"))
	styleSelected = lipgloss.NewStyle().Background(lipgloss.Color("#1E293B")).Foreground(lipgloss.Color("#F8FAFC")).Bold(true)
	styleActive   = lipgloss.NewStyle().Foreground(lipgloss.Color("#2DD4BF")).Bold(true)
	styleWarn     = lipgloss.NewStyle().Foreground(lipgloss.Color("#FBBF24"))
	styleMuted    = lipgloss.NewStyle().Foreground(lipgloss.Color("#64748B"))
	styleBox      = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("#334155")).Padding(0, 1)
	styleBtn      = lipgloss.NewStyle().Padding(0, 1).Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("#475569"))
	styleBtnFocus = lipgloss.NewStyle().Padding(0, 1).Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("#2DD4BF")).Foreground(lipgloss.Color("#2DD4BF")).Bold(true)
)

func Run(cat *catalog.Catalog, channels []brave.ChannelInfo, profileName, backupDir, policyFile, persist string, channelIDs []string) error {
	st := runner.ReadInitialState(cat, channels, profileName, policyFile)
	m := Model{
		cat:         cat,
		st:          st,
		initial:     st.Clone(),
		channels:    channels,
		onlyOrigin:  brave.OnlyOriginInstalled(channels),
		profileName: profileName,
		backupDir:   backupDir,
		policyFile:  policyFile,
		persist:     persist,
		channelIDs:  channelIDs,
		folded:      map[string]bool{},
		showDesc:    true,
		width:       100,
		height:      30,
	}
	// On launch, categories holding a managed setting open; empty ones stay folded
	for _, c := range cat.Categories {
		n, _ := m.categoryCount(c.ID)
		m.folded[c.ID] = n == 0
	}
	dn, _ := m.categoryCount("dns")
	m.folded["dns"] = dn == 0
	m.rebuildRows()

	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

func (m *Model) categoryCount(catID string) (int, int) {
	if catID == "dns" {
		total := 1
		on := 0
		if m.st.DnsMode != "" && m.st.DnsMode != "unmanaged" {
			on = 1
		}
		return on, total
	}
	on, total := 0, 0
	for i := range m.cat.Policies {
		p := &m.cat.Policies[i]
		if p.Category != catID || !p.SupportsCurrentOS() {
			continue
		}
		if m.onlyOrigin && p.OriginInert {
			continue
		}
		total++
		if m.st.IsPolicyItemActive(p) {
			on++
		}
	}
	for i := range m.cat.Preferences {
		pr := &m.cat.Preferences[i]
		if pr.Category != catID {
			continue
		}
		total++
		if m.st.Preferences[pr.ID] {
			on++
		}
	}
	return on, total
}

func (m *Model) rebuildRows() {
	m.rows = nil
	q := strings.ToLower(strings.TrimSpace(m.searchQuery))

	for _, c := range m.cat.Categories {
		var children []displayRow
		for i := range m.cat.Policies {
			p := &m.cat.Policies[i]
			if p.Category != c.ID || !p.SupportsCurrentOS() {
				continue
			}
			if q != "" && !matchesQuery(q, p.Title, p.Key, p.Description) {
				continue
			}
			children = append(children, displayRow{
				kind:     rowPolicy,
				catID:    c.ID,
				pol:      p,
				disabled: m.onlyOrigin && p.OriginInert,
			})
		}
		for i := range m.cat.Preferences {
			pr := &m.cat.Preferences[i]
			if pr.Category != c.ID {
				continue
			}
			if q != "" && !matchesQuery(q, pr.Title, pr.ID, pr.Description) {
				continue
			}
			children = append(children, displayRow{
				kind:  rowPref,
				catID: c.ID,
				pref:  pr,
			})
		}
		if q != "" && len(children) == 0 {
			continue
		}
		m.rows = append(m.rows, displayRow{kind: rowHeader, catID: c.ID, catName: c.Name})
		if q != "" || !m.folded[c.ID] {
			m.rows = append(m.rows, children...)
		}
	}

	// DNS Over HTTPS section
	dnsMatch := q == "" || matchesQuery(q, "DNS Over HTTPS", "DnsOverHttpsMode", "DoH Template")
	if dnsMatch {
		m.rows = append(m.rows, displayRow{kind: rowHeader, catID: "dns", catName: "DNS Over HTTPS"})
		if q != "" || !m.folded["dns"] {
			m.rows = append(m.rows,
				displayRow{kind: rowDNSMode, catID: "dns"},
				displayRow{kind: rowDNSTemplate, catID: "dns"},
			)
		}
	}

	if m.cursor >= len(m.rows) {
		m.cursor = max(0, len(m.rows)-1)
	}
}

func matchesQuery(q string, fields ...string) bool {
	words := strings.Fields(q)
	joined := strings.ToLower(strings.Join(fields, " "))
	for _, w := range words {
		if !strings.Contains(joined, w) {
			return false
		}
	}
	return true
}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case tea.KeyMsg:
		k := msg.String()
		if m.showHelp {
			if k == "esc" || k == "?" || k == "q" {
				m.showHelp = false
			}
			return m, nil
		}
		if m.editingDNS {
			switch k {
			case "enter", "esc":
				m.editingDNS = false
			case "backspace":
				if len(m.st.DnsTemplates) > 0 {
					m.st.DnsTemplates = m.st.DnsTemplates[:len(m.st.DnsTemplates)-1]
				}
			default:
				if len(msg.Runes) > 0 {
					m.st.DnsTemplates += string(msg.Runes)
				}
			}
			return m, nil
		}
		if m.searching {
			switch k {
			case "esc":
				m.searching = false
				m.searchQuery = ""
				if m.preFilterFold != nil {
					m.folded = m.preFilterFold
					m.preFilterFold = nil
				}
				m.rebuildRows()
			case "enter":
				m.searching = false
			case "backspace":
				if len(m.searchQuery) > 0 {
					m.searchQuery = m.searchQuery[:len(m.searchQuery)-1]
					m.rebuildRows()
				}
			default:
				if len(msg.Runes) > 0 {
					m.searchQuery += string(msg.Runes)
					m.rebuildRows()
				}
			}
			return m, nil
		}

		switch k {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "esc":
			if m.searchQuery != "" {
				m.searchQuery = ""
				if m.preFilterFold != nil {
					m.folded = m.preFilterFold
					m.preFilterFold = nil
				}
				m.rebuildRows()
				return m, nil
			}
			return m, tea.Quit
		case "?":
			m.showHelp = true
		case "d":
			m.showDesc = !m.showDesc
		case "/":
			m.searching = true
			m.preFilterFold = map[string]bool{}
			for k, v := range m.folded {
				m.preFilterFold[k] = v
			}
		case "c":
			allFolded := true
			for _, v := range m.folded {
				if !v {
					allFolded = false
					break
				}
			}
			for k := range m.folded {
				m.folded[k] = !allFolded
			}
			m.rebuildRows()
		case "tab":
			m.focusButtons = !m.focusButtons
		case "up", "k":
			if m.focusButtons {
				m.focusButtons = false
				m.cursor = max(0, len(m.rows)-1)
			} else if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if !m.focusButtons {
				if m.cursor+1 < len(m.rows) {
					m.cursor++
				} else {
					m.focusButtons = true
				}
			}
		case "pgup":
			m.focusButtons = false
			m.cursor = max(0, m.cursor-10)
		case "pgdown":
			m.focusButtons = false
			m.cursor = min(len(m.rows)-1, m.cursor+10)
		case "home":
			m.focusButtons = false
			m.cursor = 0
		case "end":
			m.focusButtons = false
			m.cursor = max(0, len(m.rows)-1)
		case "left", "h":
			if m.focusButtons {
				m.btnIndex = (m.btnIndex + len(buttons) - 1) % len(buttons)
			} else {
				m.handleLeftRight(-1)
			}
		case "right", "l":
			if m.focusButtons {
				m.btnIndex = (m.btnIndex + 1) % len(buttons)
			} else {
				m.handleLeftRight(1)
			}
		case " ", "enter":
			if m.focusButtons {
				return m.pressButton()
			}
			m.handleActivate()
		}
		m.ensureScroll()
	}
	return m, nil
}

func (m *Model) handleLeftRight(dir int) {
	if len(m.rows) == 0 {
		return
	}
	r := m.rows[m.cursor]
	switch r.kind {
	case rowHeader:
		m.folded[r.catID] = dir < 0
		m.rebuildRows()
	case rowPolicy:
		if r.pol.Control == "select" && !r.disabled {
			opts := r.pol.Options
			curIdx := 0
			if curVal, ok := m.st.Policies[r.pol.Key]; ok {
				for i, o := range opts {
					if o.Value != nil && state.ValuesEqual(o.Value, curVal) {
						curIdx = i
						break
					}
				}
			}
			next := (curIdx + dir + len(opts)) % len(opts)
			m.st.SetSelectPolicy(r.pol, opts[next].Value)
		}
	case rowDNSMode:
		modes := []string{"unmanaged", "automatic", "off", "secure", "custom"}
		idx := 0
		for i, md := range modes {
			if md == m.st.DnsMode {
				idx = i
				break
			}
		}
		m.st.DnsMode = modes[(idx+dir+len(modes))%len(modes)]
	}
}

func (m *Model) handleActivate() {
	if len(m.rows) == 0 {
		return
	}
	r := m.rows[m.cursor]
	switch r.kind {
	case rowHeader:
		m.folded[r.catID] = !m.folded[r.catID]
		m.rebuildRows()
	case rowPolicy:
		if r.disabled {
			m.statusMsg = "Compiled out of Brave Origin (inactive)."
			return
		}
		if r.pol.Control == "select" {
			m.handleLeftRight(1)
			return
		}
		warn, err := m.st.TogglePolicy(m.cat, r.pol)
		if err != nil {
			m.statusMsg = "Blocked: " + err.Error()
		} else if warn != "" {
			m.statusMsg = "Warning: " + warn
		} else {
			m.statusMsg = ""
		}
	case rowPref:
		m.st.Preferences[r.pref.ID] = !m.st.Preferences[r.pref.ID]
	case rowDNSMode:
		m.handleLeftRight(1)
	case rowDNSTemplate:
		m.editingDNS = true
	}
}

func (m Model) pressButton() (tea.Model, tea.Cmd) {
	switch buttons[m.btnIndex] {
	case "My Setup":
		if p := m.cat.FindPreset("My Setup"); p != nil {
			warns, _ := m.st.LoadPreset(m.cat, p, false)
			m.statusMsg = "Loaded My Setup preset."
			if len(warns) > 0 {
				m.statusMsg += " " + strings.Join(warns, "; ")
			}
		}
	case "Re-sync":
		m.st = runner.ReadInitialState(m.cat, m.channels, m.profileName, m.policyFile)
		m.statusMsg = "Re-synced from machine policies and Brave Preferences."
	case "Reset":
		m.st.Reset()
		m.statusMsg = "Staged changes cleared (press Apply to remove managed policies)."
	case "Apply":
		if err := m.st.ValidateDNS(); err != nil {
			m.statusMsg = "Error: " + err.Error()
			return m, nil
		}
		if !policy.IsElevated() {
			tmp, err := os.CreateTemp("", "brave-setup-apply-*.json")
			if err != nil {
				m.statusMsg = "Error: " + err.Error()
				return m, nil
			}
			b, _ := m.st.ExportJSON()
			_, _ = tmp.Write(b)
			tmp.Close()
			args := []string{"apply", "--import", tmp.Name(), "--profile", m.profileName}
			if m.policyFile != "" {
				args = append(args, "--policy-file", m.policyFile)
			}
			if m.persist != "" {
				args = append(args, "--persist", m.persist)
			}
			if runtime.GOOS == "windows" {
				if err := policy.ElevateWithArgs(args); err != nil {
					m.statusMsg = "Elevation failed: " + err.Error()
				} else {
					m.statusMsg = "Elevated apply launched in administrator window."
				}
				return m, nil
			}
			m.statusMsg = "Run with sudo/pkexec to apply policies."
			return m, nil
		}
		res, err := runner.Apply(m.cat, m.st, m.channels, m.profileName, m.backupDir, policy.ApplyOptions{
			PolicyFile: m.policyFile,
			Channels:   m.channelIDs,
			Persist:    m.persist,
		})
		if err != nil {
			m.statusMsg = "Apply failed: " + err.Error()
		} else {
			m.statusMsg = fmt.Sprintf("Applied %d policy + %d pref change(s). Restart Brave & check brave://policy.", len(res.PolicyChanges), len(res.PrefChanges))
		}
	case "Quit":
		return m, tea.Quit
	}
	return m, nil
}

func (m *Model) ensureScroll() {
	listH := max(6, m.height-11)
	if m.cursor < m.scroll {
		m.scroll = m.cursor
	}
	if m.cursor >= m.scroll+listH {
		m.scroll = m.cursor - listH + 1
	}
}

func (m Model) View() string {
	if m.showHelp {
		return styleBox.Width(min(74, m.width-4)).Render(
			styleHeader.Render("brave-setup TUI — Key Bindings") + "\n\n" +
				"Up/Down (j/k)   Move cursor\n" +
				"Left/Right      Fold/unfold header, cycle selector, move buttons\n" +
				"Space / Enter   Toggle, cycle selector, fold/unfold, press button\n" +
				"c               Fold / unfold all sections\n" +
				"/               Search titles, keys, descriptions (Esc clears)\n" +
				"d               Show / hide description pane\n" +
				"Tab             Switch between list and button row\n" +
				"?               Toggle this help\n" +
				"q / Esc         Quit\n",
		)
	}

	var out strings.Builder
	title := fmt.Sprintf(" brave-setup  |  Channels: %d  |  Search: /  Help: ?  Desc: d ", len(m.channels))
	if m.searching {
		title = fmt.Sprintf(" Search: %s_ (Esc to clear) ", m.searchQuery)
	} else if m.searchQuery != "" {
		title = fmt.Sprintf(" Filter: %q (%d rows) — Esc to clear ", m.searchQuery, len(m.rows))
	}
	out.WriteString(styleHeader.Render(title) + "\n")

	listH := max(6, m.height-11)
	end := min(len(m.rows), m.scroll+listH)
	var listLines []string
	for i := m.scroll; i < end; i++ {
		r := m.rows[i]
		sel := !m.focusButtons && i == m.cursor
		line := m.renderRow(r, sel)
		listLines = append(listLines, line)
	}
	out.WriteString(styleBox.Width(max(40, m.width-4)).Render(strings.Join(listLines, "\n")) + "\n")

	if m.showDesc {
		desc := m.currentDesc()
		out.WriteString(styleBox.Width(max(40, m.width-4)).Render(desc) + "\n")
	}

	var btnParts []string
	for i, b := range buttons {
		if m.focusButtons && i == m.btnIndex {
			btnParts = append(btnParts, styleBtnFocus.Render(b))
		} else {
			btnParts = append(btnParts, styleBtn.Render(b))
		}
	}
	out.WriteString(strings.Join(btnParts, " ") + "\n")
	if m.statusMsg != "" {
		out.WriteString(styleWarn.Render(" "+m.statusMsg) + "\n")
	}
	return out.String()
}

func (m Model) renderRow(r displayRow, sel bool) string {
	var text string
	switch r.kind {
	case rowHeader:
		arrow := "v"
		if m.folded[r.catID] && m.searchQuery == "" {
			arrow = ">"
		}
		on, total := m.categoryCount(r.catID)
		text = styleHeader.Render(fmt.Sprintf("%s %s (%d/%d on)", arrow, r.catName, on, total))
	case rowPolicy:
		if r.disabled {
			text = styleMuted.Render(fmt.Sprintf("  [-] %s (built into Origin)", r.pol.Title))
		} else if r.pol.Control == "select" {
			curLabel := "Not managed"
			if curVal, ok := m.st.Policies[r.pol.Key]; ok {
				for _, o := range r.pol.Options {
					if o.Value != nil && state.ValuesEqual(o.Value, curVal) {
						curLabel = o.Label
						break
					}
				}
			}
			valStr := fmt.Sprintf("< %s >", curLabel)
			if curLabel != "Not managed" {
				valStr = styleActive.Render(valStr)
			}
			text = fmt.Sprintf("  %s: %s", r.pol.Title, valStr)
		} else {
			mark := "[ ]"
			if m.st.IsPolicyItemActive(r.pol) {
				mark = styleActive.Render("[x]")
			}
			warn := ""
			if r.pol.Warning != "" {
				warn = styleWarn.Render(" [!]")
			}
			text = fmt.Sprintf("  %s %s%s", mark, r.pol.Title, warn)
		}
	case rowPref:
		mark := "[ ]"
		if m.st.Preferences[r.pref.ID] {
			mark = styleActive.Render("[x]")
		}
		text = fmt.Sprintf("  %s %s %s", mark, r.pref.Title, styleMuted.Render("[Pref]"))
	case rowDNSMode:
		text = fmt.Sprintf("  DNS Mode: %s", styleActive.Render("< "+m.st.DnsMode+" >"))
	case rowDNSTemplate:
		tmpl := m.st.DnsTemplates
		if tmpl == "" {
			tmpl = "(empty)"
		}
		if m.editingDNS {
			tmpl = m.st.DnsTemplates + "_"
		}
		text = fmt.Sprintf("  DoH Template: %s (Enter to edit)", tmpl)
	}
	if sel {
		return styleSelected.Render(text)
	}
	return text
}

func (m Model) currentDesc() string {
	if m.focusButtons {
		switch buttons[m.btnIndex] {
		case "My Setup":
			return "Load the My Setup preset (keeps tabs & logins, vertical right tabs, mouseover left sidebar, aggressive Shields, DuckDuckGo, Proton Pass, Speedreader off)."
		case "Re-sync":
			return "Read current machine policies and Brave Preferences back into the UI, discarding unstaged edits."
		case "Apply":
			return "Back up existing files/registry and apply all staged policies and preferences."
		case "Reset":
			return "Clear all staged settings (press Apply to remove managed policies from the system)."
		case "Quit":
			return "Exit brave-setup."
		}
	}
	if len(m.rows) == 0 {
		return "No matching rows."
	}
	r := m.rows[m.cursor]
	switch r.kind {
	case rowPolicy:
		d := r.pol.Description
		if r.pol.Warning != "" {
			d += "\nWarning: " + r.pol.Warning
		}
		return d
	case rowPref:
		return r.pref.Description + " (Layer 2 Preference)"
	case rowDNSMode:
		return "unmanaged = user-controlled; secure/custom require a DoH template URL."
	case rowDNSTemplate:
		return "Press Enter to type a DoH template URL (e.g. https://dns.nextdns.io/<ID>)."
	default:
		return "Press Space/Enter to fold or unfold this category."
	}
}
