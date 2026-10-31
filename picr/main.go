package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	dir := flag.String("dir", "", "directory for saved sets (default: user config dir)")
	flag.Parse()

	storeDir := *dir
	if storeDir == "" {
		// An error leaves storeDir empty, which disables saving with a message in the TUI.
		storeDir, _ = DefaultStoreDir()
	}
	if _, err := tea.NewProgram(newModel(Store{Dir: storeDir})).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
