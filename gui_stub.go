//go:build !gui

package main

import (
	"fmt"

	"brave-setup/internal/catalog"
)

const guiAvailable = false

func launchGUI(_ *catalog.Catalog, _, _ string) error {
	return fmt.Errorf("this binary was built without GUI support (CLI + TUI only); build with -tags gui for the Wails GUI")
}
