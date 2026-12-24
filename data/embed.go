package data

import "embed"

//go:embed catalog.json presets/*.json
var FS embed.FS
