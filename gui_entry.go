//go:build gui

package main

import (
	"embed"

	"brave-setup/internal/catalog"
	"brave-setup/internal/gui"
)

//go:embed frontend/dist/*
var frontendAssets embed.FS

const guiAvailable = true

func launchGUI(cat *catalog.Catalog, profileName, backupDir string) error {
	return gui.Run(cat, frontendAssets, profileName, backupDir)
}
