# brave-setup

> **Note:** I vibe-coded this for myself because I don't know Go or have the deep technical background to write something like this from scratch. It works for my setup, comes with backups and undo, and you can preview everything with `--dry-run` before touching anything.

A single-binary tool to debloat and configure Brave Browser on **Windows 10/11**, **macOS**, and **Linux** (deb, rpm, Arch, Flatpak, Snap, and Brave Origin). It has a **CLI**, a **terminal UI**, and a **desktop GUI**, all sharing the same core.

Licensed under **GPL-3.0** ([LICENSE](LICENSE)). Huge thanks and credit to [SlimBrave-Neo](https://github.com/ChaoticSi1ence/SlimBrave-Neo) and [SlimBrave](https://github.com/ltx0101/SlimBrave) for the policy research, audit work, and presets.

---

## Why I built it

I wanted one tool that applies all the SlimBrave-Neo enterprise policies **plus** my own daily-driver preferences (vertical tabs on the right, clean New Tab Page, clean toolbar, DuckDuckGo, Proton Pass, Speedreader off) without breaking my open tabs or logins.

Two important safety choices compared to aggressive privacy presets:
- **No "Forget on close" (`DefaultBraveRemember1PStorageSetting`)**: Removed completely from every toggle and preset (including Maximum Privacy). On Brave 1.101/1.102 it can crash session restore with tab groups (`brave-browser#62557`) and drop open tabs. If it's already on your machine, `brave-setup` cleans it up.
- **Keep tabs and logins**: Sets *Continue where you left off* (`RestoreOnStartup=1`) and avoids clearing cookies/data on exit.

---

## Downloads & Runtime Requirements

Download from **[GitHub Releases](https://github.com/YashinSN1/BraveDebloater/releases/latest)**, or grab a binary directly:
- **Windows (x64) Desktop GUI**: [brave-setup-gui-windows-amd64.exe](https://github.com/YashinSN1/BraveDebloater/raw/main/dist/brave-setup-gui-windows-amd64.exe)
- **Windows (x64) CLI + TUI**: [brave-setup-windows-amd64.exe](https://github.com/YashinSN1/BraveDebloater/raw/main/dist/brave-setup-windows-amd64.exe)
- **Windows (arm64) CLI + TUI**: [brave-setup-windows-arm64.exe](https://github.com/YashinSN1/BraveDebloater/raw/main/dist/brave-setup-windows-arm64.exe)
- **macOS (Apple Silicon / arm64) CLI + TUI**: [brave-setup-darwin-arm64](https://github.com/YashinSN1/BraveDebloater/raw/main/dist/brave-setup-darwin-arm64)
- **macOS (Intel / x64) CLI + TUI**: [brave-setup-darwin-amd64](https://github.com/YashinSN1/BraveDebloater/raw/main/dist/brave-setup-darwin-amd64)
- **Linux (x64) CLI + TUI**: [brave-setup-linux-amd64](https://github.com/YashinSN1/BraveDebloater/raw/main/dist/brave-setup-linux-amd64)
- **Linux (arm64) CLI + TUI**: [brave-setup-linux-arm64](https://github.com/YashinSN1/BraveDebloater/raw/main/dist/brave-setup-linux-arm64)
- **Checksums**: [SHA256SUMS.txt](dist/SHA256SUMS.txt)

- **CLI & TUI (`brave-setup-*`)**: Standalone static binaries. Nothing extra to install.
- **Desktop GUI (`brave-setup-gui-*`)**:
  - **Windows 10/11**: Needs Microsoft Edge **WebView2** (already installed on Windows 11 and most Windows 10 systems).
  - **Linux**: Needs `webkit2gtk` (`libwebkit2gtk-4.1-0` / `webkit2gtk-4.1`) when built with `-tags gui`.
  - **macOS**: Uses built-in WebKit.
  - The GUI runs unprivileged and only asks for admin/sudo when you click **Apply** or **Reset**.

---

## Quick Start (Desktop App — No Terminal Needed)

1. Close Brave completely.
2. Download **[`brave-setup-gui-windows-amd64.exe`](https://github.com/YashinSN1/BraveDebloater/raw/main/dist/brave-setup-gui-windows-amd64.exe)** (or check **[GitHub Releases](https://github.com/YashinSN1/BraveDebloater/releases/latest)**).
3. Double-click it and click **Apply Recommended Setup** (accept the Windows admin prompt when asked).
4. Reopen Brave.

Need to revert? Open the app again and click **Undo Changes**.

<details>
<summary><strong>CLI &amp; Terminal UI (for Linux, macOS, or automation)</strong></summary>

```sh
# Open the interactive TUI
brave-setup

# Preview what "My Setup" would change without touching anything
brave-setup apply --dry-run

# Apply "My Setup" (add --nextdns <ID> if you want NextDNS DoH)
brave-setup apply
brave-setup apply --nextdns yourid123

# Check what is currently applied
brave-setup verify

# Undo everything and restore your exact pre-tool backups
brave-setup undo
```

</details>

### Other useful commands

```sh
# Apply a different preset
brave-setup apply --preset "Balanced Privacy"

# Import or export SlimBrave-Neo / brave-setup JSON (supports UTF-8 and UTF-16)
brave-setup apply --import ./my-settings.json
brave-setup export --export ./backup-settings.json

# Remove all policies managed by brave-setup
brave-setup apply --reset
```

### Common flags
- `--preset <name>` — `"My Setup"` (default), `"Maximum Privacy"`, `"Balanced Privacy"`, `"Performance Focused"`, `"Developer"`, `"Strict Parental Controls"`, `"Brave Origin"`
- `--nextdns <ID>` — Enables NextDNS over HTTPS (`https://dns.nextdns.io/<ID>`)
- `--doh-templates <url>` — Custom DoH template URL
- `--channels <list>` — Target specific channels (`stable,beta,nightly,dev,origin`)
- `--persist <on|off>` — macOS only (`on` generates a `.mobileconfig` for System Settings → Device Management; `off` writes `/Library/Managed Preferences/*.plist`)
- `--policy-file <path>` — Linux only, custom managed policy file path
- `--config <path>` — Use a custom `catalog.json` instead of the embedded one

---

## Good to know

- **"Managed by your organization"** will show up in Brave Settings and the menu. That's normal whenever enterprise policies are set.
- **Unmanaged Windows/macOS limits**: On personal (non-domain / non-MDM) Windows and macOS machines, Chromium/Brave may ignore `DefaultSearchProvider*`, `ExtensionInstallForcelist`, and `RestoreOnStartup`. Run `brave-setup verify` and check `brave://policy` after restarting Brave; for anything ignored, `verify` lists the manual setting to flip.
- **Updates & Safe Browsing**: Left on intentionally. The tool makes zero network requests.

---

## Tweaking settings

All policies, descriptions, presets, and Layer 2 preferences live in [`data/catalog.json`](data/catalog.json) and [`data/presets/`](data/presets/). Edit those JSON files and rebuild with `.\build.ps1`, or pass `--config ./catalog.json`.
