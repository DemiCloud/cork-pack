// SPDX-License-Identifier: LGPL-2.1-or-later

// Command cork-pack packs a directory tree for cork: it renames
// every non-8.3 component to its hashed short name and writes
// CORK/NAMES.MAP.
package main

import (
	"fmt"
	"os"

	"github.com/DemiCloud/cork-pack/namemap"
)

func main() {
	args := os.Args[1:]
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Println("usage: cork-pack SRC DST")
		return
	}
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: cork-pack SRC DST")
		os.Exit(2)
	}
	if _, err := namemap.Pack(args[0], args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "cork-pack:", err)
		os.Exit(1)
	}
}
