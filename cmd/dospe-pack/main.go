// Command dospe-pack packs a directory tree for dospe: it renames
// every non-8.3 component to its hashed short name and writes
// DOSPE/NAMES.MAP.
package main

import (
	"fmt"
	"os"

	"dospe-pack/namemap"
)

func main() {
	args := os.Args[1:]
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Println("usage: dospe-pack SRC DST")
		return
	}
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: dospe-pack SRC DST")
		os.Exit(2)
	}
	if _, err := namemap.Pack(args[0], args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "dospe-pack:", err)
		os.Exit(1)
	}
}
