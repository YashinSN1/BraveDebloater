package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"brave-setup/data"
	"brave-setup/internal/backup"
	"brave-setup/internal/brave"
	"brave-setup/internal/catalog"
	"brave-setup/internal/policy"
	"brave-setup/internal/runner"
	"brave-setup/internal/state"
	"brave-setup/internal/tui"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	// If built with -tags gui and invoked with no args, launch Wails GUI
	if len(args) == 0 {
		cat, err := catalog.Load(data.FS, "")
		if err != nil {
			return err
		}
		bdir, err := backup.DefaultDir()
		if err != nil {
			return err
		}
		if guiAvailable {
			return launchGUI(cat, "Default", bdir)
		}
		channels := brave.DetectAll("")
		return tui.Run(cat, channels, "Default", bdir, "", "", nil)
	}

	cmd := ""
	if args[0] != "" && args[0][0] != '-' {
		cmd = args[0]
		args = args[1:]
	}

	fs := flag.NewFlagSet("brave-setup", flag.ContinueOnError)
	configPath := fs.String("config", "", "Override embedded catalog.json")
	importPath := fs.String("import", "", "Import SlimBrave-Neo / brave-setup JSON file and apply")
	exportPath := fs.String("export", "", "Export current managed policies to JSON")
	presetName := fs.String("preset", "My Setup", "Preset to apply when no --import/--reset is given")
	doReset := fs.Bool("reset", false, "Remove all policies managed by brave-setup")
	doVerify := fs.Bool("verify", false, "Verify applied policies and preferences")
	doDryRun := fs.Bool("dry-run", false, "Preview changes without modifying files or registry")
	policyFile := fs.String("policy-file", "", "Custom managed policy file path (Linux)")
	dohTemplates := fs.String("doh-templates", "", "Custom DoH template URL")
	nextDNS := fs.String("nextdns", "", "Optional NextDNS profile ID")
	channelsFlag := fs.String("channels", "", "Comma-separated Brave channels (e.g. stable,beta,origin)")
	persist := fs.String("persist", "", "macOS persistence mode: on or off")
	profileName := fs.String("profile", "Default", "Brave profile directory name")
	backupDirFlag := fs.String("backup-dir", "", "Backup directory path")
	userDataFlag := fs.String("user-data-dir", "", "Override Brave User Data directory")
	elevated := fs.Bool("elevated", false, "Internal flag indicating elevation already attempted")
	showHelp := fs.Bool("help", false, "Show usage")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if *showHelp || cmd == "help" {
		printHelp(fs)
		return nil
	}

	cat, err := catalog.Load(data.FS, *configPath)
	if err != nil {
		return err
	}
	bdir := *backupDirFlag
	if bdir == "" {
		bdir, err = backup.DefaultDir()
		if err != nil {
			return err
		}
	}

	channels := brave.DetectAll(*userDataFlag)
	var channelIDs []string
	if *channelsFlag != "" {
		for _, c := range strings.Split(*channelsFlag, ",") {
			if c = strings.TrimSpace(c); c != "" {
				channelIDs = append(channelIDs, c)
			}
		}
		channels = filterChannels(channels, channelIDs)
	}

	if *exportPath != "" {
		st := runner.ReadInitialState(cat, channels, *profileName, *policyFile)
		if err := runner.ExportToFile(st, *exportPath); err != nil {
			return err
		}
		fmt.Printf("Exported settings to %s\n", *exportPath)
		return nil
	}

	if cmd == "tui" {
		return tui.Run(cat, channels, *profileName, bdir, *policyFile, *persist, channelIDs)
	}
	if cmd == "gui" {
		return launchGUI(cat, *profileName, bdir)
	}
	if cmd == "undo" {
		if !policy.IsElevated() {
			if *elevated {
				return fmt.Errorf("administrator/sudo privileges required for undo")
			}
			return policy.ElevateSelfOnce()
		}
		nf, nr, err := runner.Undo(bdir)
		if err != nil {
			return err
		}
		fmt.Printf("Restored %d file(s) and %d registry entry/entries from %s.\n", nf, nr, bdir)
		return nil
	}

	// Build target state
	st := state.New()
	if *doReset {
		st.Reset()
	} else if *importPath != "" {
		raw, err := os.ReadFile(*importPath)
		if err != nil {
			return err
		}
		skipped, warns, err := st.ImportJSON(cat, raw)
		if err != nil {
			return err
		}
		for _, s := range skipped {
			fmt.Printf("[SKIP] %s\n", s)
		}
		for _, w := range warns {
			fmt.Printf("[WARN] %s\n", w)
		}
	} else {
		p := cat.FindPreset(*presetName)
		if p == nil {
			return fmt.Errorf("unknown preset %q", *presetName)
		}
		warns, err := st.LoadPreset(cat, p, false)
		if err != nil {
			return err
		}
		for _, w := range warns {
			fmt.Printf("[WARN] %s\n", w)
		}
	}

	if *dohTemplates != "" {
		st.DnsTemplates = *dohTemplates
		if st.DnsMode == "" || st.DnsMode == "unmanaged" {
			st.DnsMode = "custom"
		}
	}
	if *nextDNS != "" {
		st.NextDNSID = *nextDNS
	}

	if cmd == "verify" || *doVerify {
		rep := runner.Verify(cat, st, channels, *profileName, *policyFile)
		for _, p := range rep.Policies {
			line := fmt.Sprintf("[%s] policy:%s — %s", p.Status, p.Name, p.Detail)
			if p.Warning != "" {
				line += fmt.Sprintf(" (note: %s)", p.Warning)
			}
			fmt.Println(line)
		}
		for _, pr := range rep.Prefs {
			fmt.Printf("[%s] pref:%s — %s\n", pr.Status, pr.ID, pr.Detail)
		}
		for _, ms := range rep.Manual {
			fmt.Printf("[MANUAL] %s — %s\n", ms.Title, ms.Description)
		}
		fmt.Printf("\nSummary: %d PASS, %d FAIL, %d MANUAL\n", rep.Pass, rep.Fail, rep.ManualN)
		fmt.Println("Reminder: Restart Brave and open brave://policy to check for errors or unknown policies.")
		if rep.Fail > 0 {
			return fmt.Errorf("%d verification check(s) failed", rep.Fail)
		}
		return nil
	}

	// Default / apply
	if !*doDryRun && !policy.IsElevated() {
		if *elevated {
			return fmt.Errorf("administrator/sudo privileges are required")
		}
		fmt.Println("Requesting administrator/sudo privileges once...")
		return policy.ElevateSelfOnce()
	}

	opts := policy.ApplyOptions{
		DryRun:     *doDryRun,
		PolicyFile: *policyFile,
		Channels:   channelIDs,
		Persist:    *persist,
	}
	res, err := runner.Apply(cat, st, channels, *profileName, bdir, opts)
	if err != nil {
		return err
	}

	prefix := ""
	if *doDryRun {
		prefix = "[DRY-RUN] "
	}
	fmt.Printf("%sApplied %d policy change(s), %d preference change(s), repaired %d profile(s).\n",
		prefix, len(res.PolicyChanges), len(res.PrefChanges), len(res.Repaired))
	for _, c := range res.PolicyChanges {
		fmt.Printf("  [POLICY] %s\n", c)
	}
	for _, c := range res.PrefChanges {
		fmt.Printf("  [PREF]   %s\n", c)
	}
	for _, r := range res.Repaired {
		fmt.Printf("  [REPAIR] Cleaned stray braveShields exceptions in %s\n", r)
	}
	return nil
}

func filterChannels(all []brave.ChannelInfo, ids []string) []brave.ChannelInfo {
	want := map[string]bool{}
	for _, id := range ids {
		want[strings.ToLower(id)] = true
	}
	var out []brave.ChannelInfo
	for _, ch := range all {
		if want[strings.ToLower(ch.ID)] {
			out = append(out, ch)
		}
	}
	return out
}

func printHelp(fs *flag.FlagSet) {
	fmt.Println("brave-setup — Brave debloat & hardening tool (GPL-3.0)")
	fmt.Println("Usage:")
	fmt.Println("  brave-setup                  Launch TUI (or Wails GUI if built with -tags gui)")
	fmt.Println("  brave-setup apply [flags]    Apply preset, --import, or --reset")
	fmt.Println("  brave-setup tui              Launch terminal UI")
	fmt.Println("  brave-setup gui              Launch Wails GUI (if built with -tags gui)")
	fmt.Println("  brave-setup verify [flags]   Verify applied policies and preferences")
	fmt.Println("  brave-setup undo             Restore pre-tool backups")
	fmt.Println("\nFlags:")
	fs.PrintDefaults()
}
