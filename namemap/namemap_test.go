// SPDX-License-Identifier: LGPL-2.1-or-later

package namemap

import (
	"bytes"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValid83(t *testing.T) {
	cases := []struct {
		name string
		ok   bool
	}{
		{"A", true},
		{"ABCDEFGH", true},
		{"ABCDEFGHI", false},
		{"A.B", true},
		{"ABCDEFGH.BCD", true},
		{"A.BCDE", false},
		{"A B", false},
		{"A.B.C", false},
		{"a.b", true},
		{"", false},
		{"A.", false},
		{".A", false},
		{"A+B", false},
		{"A!B#C$D", true},
		{"A-B_C^D", true},
		{"A`B{C}D~", true},
		{"SAVEGA~1", true},
		{"A\"B", false},
		{"A:B", false},
	}
	for _, c := range cases {
		if got := Valid83(c.name); got != c.ok {
			t.Errorf("Valid83(%q) = %v, want %v", c.name, got, c.ok)
		}
	}
}

func TestShortNameStable(t *testing.T) {
	a := ShortName("Saved Games", "Slot 1.sav", nil)
	b := ShortName("Saved Games", "Slot 1.sav", nil)
	if a != b {
		t.Fatalf("not stable: %q vs %q", a, b)
	}
	if !Valid83(a) {
		t.Fatalf("not a valid 8.3 name: %q", a)
	}
	if !strings.HasSuffix(a, ".SAV") {
		t.Errorf("extension not kept: %q", a)
	}
}

func TestShortNameCollision(t *testing.T) {
	first := ShortName("Saved Games", "Slot 1.sav", nil)
	taken := map[string]bool{strings.ToUpper(first): true}
	isTaken := func(s string) bool { return taken[strings.ToUpper(s)] }
	second := ShortName("Saved Games", "Slot 1.sav", isTaken)
	if second == first {
		t.Fatalf("collision not resolved: %q", second)
	}
	if !Valid83(second) {
		t.Fatalf("collision name not valid 8.3: %q", second)
	}
	again := ShortName("Saved Games", "Slot 1.sav", isTaken)
	if again != second {
		t.Fatalf("collision resolution not stable: %q vs %q", second, again)
	}
}

func TestShortNameKnownAnswer(t *testing.T) {
	// FNV-1a 64 of "SAVED GAMES", first 8 base-32 characters.
	h := fnv.New64a()
	h.Write([]byte("SAVED GAMES"))
	sum := h.Sum64()
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	var want strings.Builder
	for i := 0; i < 8; i++ {
		shift := 64 - 5*(i+1)
		want.WriteByte(alphabet[(sum>>shift)&0x1F])
	}
	got := ShortName("", "Saved Games", nil)
	if got != want.String() {
		t.Fatalf("ShortName = %q, want %q (hash %x)", got, want.String(), sum)
	}
	if got != "SXX3YOOY" {
		t.Fatalf("ShortName = %q, want SXX3YOOY", got)
	}
}

func TestMapRoundTrip(t *testing.T) {
	m := NewMap()
	m.Add("K7Q2M9XA.SAV", "Saved Games\\Slot 1.sav")
	m.Add("AB3X92QZ", "Saved Games")
	m.Add("Q2M9XAK7.DAT", "data\\Level One.dat")
	var buf bytes.Buffer
	if _, err := m.WriteTo(&buf); err != nil {
		t.Fatal(err)
	}
	orig := append([]byte(nil), buf.Bytes()...)
	m2, err := Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	var buf2 bytes.Buffer
	if _, err := m2.WriteTo(&buf2); err != nil {
		t.Fatal(err)
	}
	if buf2.String() != string(orig) {
		t.Fatalf("round trip not byte-for-byte:\n%q\n%q", string(orig), buf2.String())
	}
	if got, ok := m2.Long("k7q2m9xa.sav"); !ok || got != "Saved Games\\Slot 1.sav" {
		t.Errorf("Long = %q, %v", got, ok)
	}
	if got, ok := m2.Short("saved games\\slot 1.sav"); !ok || got != "K7Q2M9XA.SAV" {
		t.Errorf("Short = %q, %v", got, ok)
	}
}

func TestReadRejectsBadHeader(t *testing.T) {
	if _, err := Read(strings.NewReader("CORK-NAMES 2\r\n")); err == nil {
		t.Fatal("want error for wrong header")
	}
	if _, err := Read(strings.NewReader("")); err == nil {
		t.Fatal("want error for empty input")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPack(t *testing.T) {
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "Saved Games"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(src, "Saved Games", "Slot 1.sav"), "save")
	writeFile(t, filepath.Join(src, "README.TXT"), "readme")
	if err := os.MkdirAll(filepath.Join(src, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(src, "data", "Level One.dat"), "level")

	dst := filepath.Join(t.TempDir(), "out")
	m, err := Pack(src, dst)
	if err != nil {
		t.Fatal(err)
	}

	// Every name in the destination tree is valid 8.3.
	err = filepath.Walk(dst, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !Valid83(info.Name()) {
			t.Errorf("invalid 8.3 name in destination: %q", info.Name())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Valid names are kept as-is.
	if _, err := os.Stat(filepath.Join(dst, "README.TXT")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "DATA")); err != nil {
		t.Error(err)
	}

	// The map file exists and its lines resolve both ways.
	data, err := os.ReadFile(filepath.Join(dst, "CORK", "NAMES.MAP"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\r\n"), "\r\n")
	if lines[0] != "CORK-NAMES 1" {
		t.Fatalf("bad header: %q", lines[0])
	}
	if len(lines) != 4 {
		t.Fatalf("want 3 renamed lines, got %d: %q", len(lines)-1, data)
	}
	for _, line := range lines[1:] {
		i := strings.IndexByte(line, '\t')
		if i < 0 {
			t.Fatalf("no tab in line %q", line)
		}
		short, long := line[:i], line[i+1:]
		if got, ok := m.Long(short); !ok || got != long {
			t.Errorf("Long(%q) = %q, %v; want %q", short, got, ok, long)
		}
		if got, ok := m.Short(long); !ok || got != short {
			t.Errorf("Short(%q) = %q, %v; want %q", long, got, ok, short)
		}
	}

	// Valid names are not listed.
	if _, ok := m.Short("README.TXT"); ok {
		t.Error("README.TXT should not be in the map")
	}

	// Contents were copied.
	got, err := os.ReadFile(filepath.Join(dst, "README.TXT"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "readme" {
		t.Errorf("content = %q", got)
	}
}

func TestPackRefusesNonEmptyDst(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	if err := os.WriteFile(filepath.Join(dst, "x"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Pack(src, dst); err == nil {
		t.Fatal("want error for non-empty destination")
	}
}

func TestPackRejectsCaseCollision(t *testing.T) {
	for _, names := range [][2]string{
		{"Save.dat", "SAVE.DAT"},
		{"Saved Games", "saved games"},
	} {
		src := t.TempDir()
		writeFile(t, filepath.Join(src, names[0]), "a")
		writeFile(t, filepath.Join(src, names[1]), "b")
		_, err := Pack(src, filepath.Join(t.TempDir(), "out"))
		if err == nil || !strings.Contains(err.Error(), "differ only in case") {
			t.Errorf("%v: err = %v, want case-collision error", names, err)
		}
	}
}

func TestNamerAndLongPath(t *testing.T) {
	n := NewNamer()
	paths := []string{`Saved Games\Slot 1.sav`, `Saved Games\ok.txt`, `readme.txt`, `Data\LONGFILENAME.DAT`}
	short := map[string]string{}
	for _, p := range paths {
		short[p] = n.Add(p, false)
	}
	m := n.Map()
	if short[`readme.txt`] != "README.TXT" {
		t.Errorf("valid name: got %q", short[`readme.txt`])
	}
	dir := strings.Split(short[`Saved Games\Slot 1.sav`], `\`)[0]
	if !Valid83(dir) || short[`Saved Games\ok.txt`] != dir+`\OK.TXT` {
		t.Errorf("parent not shared: %q, %q", short[`Saved Games\Slot 1.sav`], short[`Saved Games\ok.txt`])
	}
	if got := n.Add(`Saved Games\Slot 1.sav`, false); got != short[`Saved Games\Slot 1.sav`] {
		t.Errorf("not stable: %q", got)
	}
	for _, p := range paths {
		if got := m.LongPath(short[p]); !strings.EqualFold(got, p) {
			t.Errorf("LongPath(%q) = %q, want %q", short[p], got, p)
		}
	}
	if got := m.LongPath(`NOPE\X.TXT`); got != `NOPE\X.TXT` {
		t.Errorf("unmapped path changed: %q", got)
	}
}
