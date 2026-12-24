# brave-setup

Debloat, harden, and configure Brave Browser on **Windows 10/11**, **macOS**, and **Linux** (Arch, deb/rpm, Flatpak, Snap, Brave Origin) from a single Go core with **CLI**, **Bubble Tea TUI**, and **Wails v2 GUI**.

Licensed under **GPL-3.0** (see [LICENSE](LICENSE)). Credits to [SlimBrave-Neo](https://github.com/ChaoticSi1ence/SlimBrave-Neo) and [SlimBrave](https://github.com/ltx0101/SlimBrave) for the policy audit and preset inventory.

---

## Features & Session-Safety Guarantees

- **Full SlimBrave-Neo Policy Parity**: All 91 curated Chromium & Brave policy rows across 7 categories + DNS Over HTTPS + 6 presets (*Maximum Privacy*, *Balanced Privacy*, *Performance Focused*, *Developer*, *Strict Parental Controls*, *Brave Origin*).
- **7th Preset — "My Setup" + Appearance Category**:
  - **Keep Tabs & Logins**: Sets `RestoreOnStartup=1` (*Continue where you left off*). Does not clear browsing data/cookies on exit.
  - **Forget on Close Removed (`DefaultBraveRemember1PStorageSetting`)**: Excluded from all presets and toggles, rejected on import, and actively removed if already present on the machine (prevents Brave 1.101/1.102 session-restore tab group crashes, `brave-browser#62557`).
  - **Speedreader Off**: `BraveSpeedreaderEnabled=false`.
  - **Shields**: Aggressive ad blocking, Standard fingerprinting protection, Strict HTTPS, hide blocked count, don't store broken-site contact info.
  - **Appearance, Toolbar & NTP**: Vertical tabs on the right (hidden when minimized, expand on hover, close button hidden, middle-click close, hover card with preview), rounded corners, left sidebar on mouseover, address bar autocomplete off, clean NTP (background images kept; sponsored images, search/Leo widgets, top sites, clock, cards hidden), clean toolbar.
  - **Search & Extensions**: DuckDuckGo default search + Proton Pass (`ghmbeldphafepmbegfdlkpapadhbakde`), blocking conflicting extensions/incognito/variations rules.
  - **Optional NextDNS**: `--nextdns <ID>` or GUI input (never ships a placeholder ID).
- **Safe Backups & Undo**: Backs up every modified file and registry value before changing it; `undo` restores the exact backup.
- **No Network Calls & Auto-Updates Preserved**: Zero network requests from `brave-setup`; Brave updates and Safe Browsing remain enabled.

---

## Runtime Requirements

- **CLI & TUI (`brave-setup-*`)**: Static binaries (`CGO_ENABLED=0`) — **no runtime dependencies** on Windows, macOS, or Linux.
- **Wails GUI (`brave-setup-gui-*`)**:
  - **Windows 10/11**: Requires Microsoft Edge **WebView2** Runtime (pre-installed on Windows 11 and modern Windows 10).
  - **Linux**: Requires `webkit2gtk` (e.g., `libwebkit2gtk-4.1-0` / `webkit2gtk-4.1`) when building/running with `-tags gui`.
  - **macOS**: Uses built-in system **WebKit** (no extra runtime).
  - The GUI runs unprivileged; only **Apply** / **Reset** prompts for elevation (`runas` UAC / `pkexec` / `osascript`).

---

## Usage

Close Brave completely before running `apply`, `reset`, or `undo`.

```sh
# Launch Bubble Tea TUI (or Wails GUI for the -gui binary)
brave-setup

# Preview My Setup without modifying the system
brave-setup apply --dry-run

# Apply My Setup (with optional NextDNS ID)
brave-setup apply --nextdns <YOUR_ID>

# Import a SlimBrave-Neo / brave-setup JSON (UTF-8 or UTF-16)
brave-setup apply --import ./preset.json

# Export current managed policies
brave-setup export --export ./my-policies.json

# Remove all policies managed by brave-setup
brave-setup apply --reset

# Verify applied policies and preferences
brave-setup verify

# Restore pre-tool backups
brave-setup undo
```

### Additional Flags
- `--preset <name>`: `"My Setup"` (default), `"Maximum Privacy"`, `"Balanced Privacy"`, `"Performance Focused"`, `"Developer"`, `"Strict Parental Controls"`, `"Brave Origin"`
- `--config <path>`: Override embedded `data/catalog.json`
- `--policy-file <path>`: Custom managed policy file path (Linux)
- `--doh-templates <url>`: Custom DoH template URL
- `--channels <list>`: Comma-separated channels (`stable,beta,nightly,dev,origin`)
- `--persist <on|off>`: macOS persistence (`on` stages `.mobileconfig` for System Settings → Device Management approval; `off` writes `/Library/Managed Preferences/*.plist`)

---

## What Is Locked & Known Caveats

- **"Managed by your organization"** appears in Brave Settings and the main menu whenever enterprise policies are active.
- **Unmanaged Windows/macOS**: `DefaultSearchProvider*`, `ExtensionInstallForcelist`, and `RestoreOnStartup` may be ignored on non-domain/non-MDM machines; `verify` flags these and lists manual fallback steps (*Settings > Get started > On startup*, *Settings > Search engine*).
- Always restart Brave and check `brave://policy` after applying.

---

## Updating Data Files

All policies, preferences, descriptions, exclusions, and presets live in `data/catalog.json` and `data/presets/*.json`. Update those JSON files and rebuild (or pass `--config ./catalog.json`).
