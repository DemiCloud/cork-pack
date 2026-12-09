// SPDX-License-Identifier: LGPL-2.1-or-later

// Package namemap implements the cork long-name map, specification
// version 1 (docs/longnames.md): 8.3 validation, hashed short names,
// the NAMES.MAP file format, and directory packing.
package namemap

import (
	"bytes"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// upperASCII upper-cases ASCII letters only; other bytes pass through.
func upperASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - ('a' - 'A')
		}
	}
	return string(b)
}

// validChar reports whether c (already upper-cased) may appear in an
// 8.3 name: A-Z 0-9 ! # $ % & ' ( ) - @ ^ _ ` { } ~.
func validChar(c byte) bool {
	if c >= 'A' && c <= 'Z' {
		return true
	}
	if c >= '0' && c <= '9' {
		return true
	}
	switch c {
	case '!', '#', '$', '%', '&', '\'', '(', ')', '-', '@', '^', '_', '`', '{', '}', '~':
		return true
	}
	return false
}

// allValid reports whether every byte of s is a valid 8.3 character
// after upper-casing.
func allValid(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if !validChar(c) {
			return false
		}
	}
	return true
}

// Valid83 reports whether name is a valid 8.3 component: base 1-8
// characters, optional dot and extension 1-3 characters, characters
// A-Z 0-9 ! # $ % & ' ( ) - @ ^ _ ` { } ~ after upper-casing.
func Valid83(name string) bool {
	if name == "" {
		return false
	}
	i := strings.LastIndexByte(name, '.')
	base, ext := name, ""
	hasExt := false
	if i >= 0 {
		base, ext, hasExt = name[:i], name[i+1:], true
	}
	if len(base) < 1 || len(base) > 8 || !allValid(base) {
		return false
	}
	return !hasExt || (len(ext) >= 1 && len(ext) <= 3 && allValid(ext))
}

const b32Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"

// base32Prefix returns the first n characters of the RFC 4648 base-32
// encoding (alphabet A-Z2-7, no padding) of the 64-bit value h.
func base32Prefix(h uint64, n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		shift := 64 - 5*(i+1)
		if shift < 0 {
			shift = 0
		}
		b.WriteByte(b32Alphabet[(h>>shift)&0x1F])
	}
	return b.String()
}

func fnv1a64(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return h.Sum64()
}

// hashedShortName returns the hashed short name for the component with
// long relative path longParentPath + `\` + name, resolving collisions
// with taken.
func hashedShortName(longParentPath, name string, taken func(string) bool) string {
	longPath := name
	if longParentPath != "" {
		longPath = longParentPath + `\` + name
	}
	upper := upperASCII(longPath)
	ext := ""
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		e := name[i+1:]
		if len(e) >= 1 && len(e) <= 3 && allValid(e) {
			ext = upperASCII(e)
		}
	}
	for counter := 0; ; counter++ {
		h := fnv1a64(upper)
		if counter > 0 {
			h = fnv1a64(upper + "\x00" + strconv.Itoa(counter))
		}
		cand := base32Prefix(h, 8)
		if ext != "" {
			cand += "." + ext
		}
		if !taken(cand) {
			return cand
		}
	}
}

// ShortName returns the short name for the component name in the
// directory longParentPath (long relative paths, `\` separated).
//
// A name that is already a valid 8.3 component is kept, upper-cased.
// Any other name gets a base of the first 8 characters of the base-32
// encoding (RFC 4648 alphabet A-Z2-7, no padding) of the 64-bit FNV-1a
// hash of the upper-cased long relative path (parent's long path + `\`
// + name), plus the long name's last extension upper-cased if it is
// 1-3 valid characters, otherwise no extension.
//
// taken reports whether a short name already exists in that directory,
// mapped or not. On a collision the long path is hashed followed by a
// NUL byte and a decimal counter (1, 2, ...) until the name is free.
func ShortName(longParentPath, name string, taken func(string) bool) string {
	if taken == nil {
		taken = func(string) bool { return false }
	}
	if Valid83(name) {
		return upperASCII(name)
	}
	return hashedShortName(longParentPath, name, taken)
}

type entry struct {
	short string
	long  string
}

// Map is an ordered set of short/long name pairs.
type Map struct {
	entries     []entry
	shortToLong map[string]string
	longToShort map[string]string
}

// NewMap returns an empty Map.
func NewMap() *Map {
	return &Map{
		shortToLong: map[string]string{},
		longToShort: map[string]string{},
	}
}

// Add records a renamed component.
func (m *Map) Add(short, long string) {
	m.entries = append(m.entries, entry{short: short, long: long})
	m.shortToLong[upperASCII(short)] = long
	m.longToShort[upperASCII(long)] = short
}

// Long returns the long path for short, case-insensitively.
func (m *Map) Long(short string) (string, bool) {
	v, ok := m.shortToLong[upperASCII(short)]
	return v, ok
}

// Short returns the short path for long, case-insensitively.
func (m *Map) Short(long string) (string, bool) {
	v, ok := m.longToShort[upperASCII(long)]
	return v, ok
}

// header is the first line of a NAMES.MAP file.
const header = "CORK-NAMES 1"

// WriteTo writes the map to w in the NAMES.MAP format: the header
// line, then one line per entry, <short path><TAB><long path>, lines
// ending CR LF, in insertion order (parents before children). It
// returns the number of bytes written.
func (m *Map) WriteTo(w io.Writer) (int64, error) {
	var b bytes.Buffer
	b.WriteString(header + "\r\n")
	for _, e := range m.entries {
		b.WriteString(e.short + "\t" + e.long + "\r\n")
	}
	n, err := w.Write(b.Bytes())
	return int64(n), err
}

// Read reads a NAMES.MAP file.
func Read(r io.Reader) (*Map, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	if len(lines) == 0 || lines[0] != header {
		return nil, errors.New("namemap: missing header CORK-NAMES 1")
	}
	m := NewMap()
	for _, line := range lines[1:] {
		if line == "" {
			continue
		}
		i := strings.IndexByte(line, '\t')
		if i < 1 || i == len(line)-1 {
			return nil, fmt.Errorf("namemap: malformed line %q", line)
		}
		m.Add(line[:i], line[i+1:])
	}
	return m, nil
}

// Namer assigns short names to long relative paths, one at a time, as
// Pack does. Paths use `\` and are relative to C:\. Add parents before
// children, or let Add name them: every missing parent is added first.
type Namer struct {
	m          *Map
	shortOf    map[string]string          // long path -> short path, every path named
	shortDirOf map[string]string          // long dir path -> short dir path
	namesInDir map[string]map[string]bool // short dir path -> short names in it
}

// NewNamer returns a Namer with nothing named.
func NewNamer() *Namer {
	return &Namer{
		m:          NewMap(),
		shortOf:    map[string]string{},
		shortDirOf: map[string]string{"": ""},
		namesInDir: map[string]map[string]bool{"": {}},
	}
}

// Map is the map of everything named so far, in the order it was named.
func (n *Namer) Map() *Map { return n.m }

// Add names the component longRel (a long relative path), and any parent
// not yet named, and returns its short path. isDir says whether longRel
// holds other paths; it must be the same each time a path is added. The
// same path added twice gets the same short path.
func (n *Namer) Add(longRel string, isDir bool) string {
	parentLong, name := "", longRel
	if i := strings.LastIndexByte(longRel, '\\'); i >= 0 {
		parentLong, name = longRel[:i], longRel[i+1:]
	}
	if s, ok := n.shortOf[longRel]; ok {
		return s
	}
	parentShort, ok := n.shortDirOf[parentLong]
	if !ok {
		parentShort = n.Add(parentLong, true)
	}
	dirNames := n.namesInDir[parentShort]
	taken := func(s string) bool { return dirNames[upperASCII(s)] }

	upper := upperASCII(name)
	var short string
	if Valid83(name) && !taken(upper) {
		short = upper
	} else {
		short = hashedShortName(parentLong, name, taken)
	}
	dirNames[short] = true

	shortPath := short
	if parentShort != "" {
		shortPath = parentShort + `\` + short
	}
	if short != upper {
		n.m.Add(shortPath, longRel)
	}
	n.shortOf[longRel] = shortPath
	if isDir {
		n.shortDirOf[longRel] = shortPath
		n.namesInDir[shortPath] = map[string]bool{}
	}
	return shortPath
}

// LongPath returns the long path of the short path p: the longest
// prefix of p the map lists is replaced by its long path, case-
// insensitively; components after it are valid 8.3 names and stay.
func (m *Map) LongPath(p string) string {
	parts := strings.Split(p, `\`)
	for k := len(parts); k >= 1; k-- {
		if long, ok := m.Long(strings.Join(parts[:k], `\`)); ok {
			return strings.Join(append([]string{long}, parts[k:]...), `\`)
		}
	}
	return p
}

// Pack copies the tree at srcDir to dstDir, renaming every component
// (directories and files) that is not a valid 8.3 name to its hashed
// short name and upper-casing valid ones, and writes CORK/NAMES.MAP
// in dstDir. dstDir must not exist or must be empty. It fails if two
// siblings differ only in case (ASCII).
func Pack(srcDir, dstDir string) (*Map, error) {
	if fi, err := os.Stat(dstDir); err == nil {
		if !fi.IsDir() {
			return nil, fmt.Errorf("pack: %s is not a directory", dstDir)
		}
		entries, err := os.ReadDir(dstDir)
		if err != nil {
			return nil, err
		}
		if len(entries) > 0 {
			return nil, fmt.Errorf("pack: destination %s is not empty", dstDir)
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return nil, err
	}

	nm := NewNamer()
	foldedInDir := map[string]string{} // long dir path + `\` + upper name -> name seen

	// dstPath joins the `\`-separated short path to dstDir using the
	// host path separator.
	dstPath := func(shortPath string) string {
		parts := strings.Split(shortPath, `\`)
		return filepath.Join(append([]string{dstDir}, parts...)...)
	}

	err := filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		longRel := strings.ReplaceAll(rel, string(os.PathSeparator), `\`)
		name := filepath.Base(path)
		parentLong := ""
		if i := strings.LastIndexByte(longRel, '\\'); i >= 0 {
			parentLong = longRel[:i]
		}
		// Windows 98 names are case-insensitive: two siblings that differ
		// only in case cannot both exist there, and the map could not
		// tell them apart.
		foldKey := parentLong + `\` + upperASCII(name)
		if prev, dup := foldedInDir[foldKey]; dup {
			return fmt.Errorf("pack: %q and %q in %q differ only in case", prev, name, "\\"+parentLong)
		}
		foldedInDir[foldKey] = name
		shortPath := nm.Add(longRel, info.IsDir())

		if info.IsDir() {
			if err := os.MkdirAll(dstPath(shortPath), 0o755); err != nil {
				return err
			}
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(dstPath(shortPath)), 0o755); err != nil {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		dst, err := os.Create(dstPath(shortPath))
		if err != nil {
			src.Close()
			return err
		}
		_, copyErr := io.Copy(dst, src)
		src.Close()
		closeErr := dst.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if err != nil {
		return nil, err
	}

	corkDir := filepath.Join(dstDir, "CORK")
	if err := os.MkdirAll(corkDir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.Create(filepath.Join(corkDir, "NAMES.MAP"))
	if err != nil {
		return nil, err
	}
	if _, err := nm.Map().WriteTo(f); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	return nm.Map(), nil
}
