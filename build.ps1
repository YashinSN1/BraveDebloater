$ErrorActionPreference = "Stop"

$GoExe = "go"
$LocalGo = "C:\Users\akbar\.gemini\antigravity\brain\66d21575-4b38-4531-92c7-b376c05dffe6\scratch\go\bin\go.exe"
if (-not (Get-Command $GoExe -ErrorAction SilentlyContinue) -and (Test-Path $LocalGo)) {
    $GoExe = $LocalGo
}

New-Item -ItemType Directory -Force -Path "dist" | Out-Null
Remove-Item "dist\*" -Force -ErrorAction SilentlyContinue

$Targets = @(
    @{ OS = "windows"; ARCH = "amd64"; EXT = ".exe" },
    @{ OS = "windows"; ARCH = "arm64"; EXT = ".exe" },
    @{ OS = "darwin";  ARCH = "amd64"; EXT = "" },
    @{ OS = "darwin";  ARCH = "arm64"; EXT = "" },
    @{ OS = "linux";   ARCH = "amd64"; EXT = "" },
    @{ OS = "linux";   ARCH = "arm64"; EXT = "" }
)

foreach ($t in $Targets) {
    $env:CGO_ENABLED = "0"
    $env:GOOS = $t.OS
    $env:GOARCH = $t.ARCH
    $out = "dist/brave-setup-$($t.OS)-$($t.ARCH)$($t.EXT)"
    Write-Host "Building $out (CLI + TUI)..."
    & $GoExe build -trimpath -ldflags="-s -w" -o $out .
    if ($LASTEXITCODE -ne 0) { throw "Build failed for $out" }
}

# Build Windows x64 Wails GUI binary
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$guiOut = "dist/brave-setup-gui-windows-amd64.exe"
Write-Host "Building $guiOut (Wails GUI)..."
& $GoExe build -tags gui -trimpath -ldflags="-H windowsgui -s -w" -o $guiOut .
if ($LASTEXITCODE -ne 0) { throw "GUI build failed for $guiOut" }

Remove-Item Env:CGO_ENABLED, Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue

$Checksums = Get-ChildItem "dist\brave-setup-*" | Sort-Object Name | ForEach-Object {
    $h = (Get-FileHash $_.FullName -Algorithm SHA256).Hash.ToLower()
    "$h  $($_.Name)"
}
$Checksums | Set-Content -Path "dist\SHA256SUMS.txt" -Encoding ASCII
Write-Host "Checksums written to dist\SHA256SUMS.txt"
