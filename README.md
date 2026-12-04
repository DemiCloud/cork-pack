# cork-pack

Packs a Windows 9x game folder for the cork runtime: renames every file
and directory whose name is not valid 8.3 to a hashed 8.3 name and writes
`CORK/NAMES.MAP`, so the runtime can show the game its long names under
DOSBox Pure, whose DOS has no long-name API.

    go run ./cmd/cork-pack SRC DST

- Package `namemap`: the reference implementation of the name map
  specification (cork `docs/longnames.md`, version 1). Other packers
  (doszer) import it instead of re-implementing it.
- Go, standard library only. Licence: LGPL-2.1-or-later (`COPYING`).
