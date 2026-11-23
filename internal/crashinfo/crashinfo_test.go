package crashinfo

import (
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	src := `# Crash Information
AppName: Victoria 3
AppVersion: 1.13.11
DLC_1: Voice of the People Preorder
Mod_10: Tenth Mod
Mod_1: [1.13] Community Mod Framework
Mod_2: "Map Pattern: Solid Occupation Color"
`
	m, err := Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if m.GameVersion != "1.13.11" {
		t.Errorf("GameVersion = %q", m.GameVersion)
	}
	want := []string{"[1.13] Community Mod Framework", "Map Pattern: Solid Occupation Color", "Tenth Mod"}
	if !slices.Equal(m.Mods, want) {
		t.Errorf("Mods = %q, want %q", m.Mods, want)
	}
}
