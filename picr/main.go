package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	path := flag.String("file", "", "route list file (default: user config dir)")
	flag.Parse()

	store := Store{Path: *path}
	if store.Path == "" {
		// An error leaves Path empty, which disables saving with a message in the TUI.
		store.Path, _ = DefaultStorePath()
	}
	m, err := newModel(store)
	if err != nil {
		fmt.Fprintln(os.Stderr, "can't read saved routes:", err)
		os.Exit(1)
	}
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
