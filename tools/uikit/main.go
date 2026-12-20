// Command uikit writes the generated part of the UI kit: npm run ui-kit.
package main

import (
	"flag"
	"fmt"
	"os"

	"pk95core/internal/uikit"
)

func main() {
	root := flag.String("root", ".", "Ordner des Repositorys")
	out := flag.String("out", "", "Zielordner statt ui-kit/")
	flag.Parse()
	target := *out
	if target == "" {
		target = *root + "/ui-kit"
	}
	if err := uikit.Write(*root, target); err != nil {
		fmt.Fprintln(os.Stderr, "UI-Kit:", err)
		os.Exit(1)
	}
	fmt.Println("UI-Kit geschrieben:", target)
}
