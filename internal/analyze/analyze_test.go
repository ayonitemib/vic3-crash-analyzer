package analyze

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ayonitemib/vic3-crash-analyzer/internal/minidump"
	"github.com/ayonitemib/vic3-crash-analyzer/internal/minidump/dumptest"
	"github.com/ayonitemib/vic3-crash-analyzer/internal/modindex"
)

func TestCandidates(t *testing.T) {
	cases := map[string][]string{
		"GetStateRegion('STATE_SHAN_STATES').GetName":      {"GetStateRegion", "STATE_SHAN_STATES", "GetName"},
		"common/buildings/apl_buildings.txt":               {"apl_buildings.txt", "apl_buildings"},
		`C:\Users\someone\Documents\Victoria 3\crashes`:    {"crashes"},
		"$concept_indian_subcontinent_short$ territory.)":  {"concept_indian_subcontinent_short"},
		"using it in an unused scripted trigger or effect": nil,
		"kts.5":   {"kts.5"},
		"rivalry": {"rivalry"},
		"Time":    nil,
	}
	for in, want := range cases {
		if got := candidates(in); !slices.Equal(got, want) {
			t.Errorf("candidates(%q) = %q, want %q", in, got, want)
		}
	}
}

const exeBase = 0x7ff600000000

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func testIndex(t *testing.T) *modindex.Index {
	tmp := t.TempDir()
	writeTree(t, tmp, map[string]string{
		"game/common/buildings/b.txt": "building_a = {\n}\n",
		"game/gui/w.gui":              "text = \"[Law.GetLawBeingEnacted]\"\n",
		"one/common/pm/pm.txt":        "pm_one = {\n}\nREPLACE:building_a = {\n}\n",
		"two/gfx/two_art.dds":         "",
	})
	return modindex.Build(filepath.Join(tmp, "game"), []modindex.Source{
		{Name: "Mod One", Dir: filepath.Join(tmp, "one")},
		{Name: "Mod Two", Dir: filepath.Join(tmp, "two")},
	}, nil)
}

func dump(t *testing.T, params []uint64, addr uint64, stack ...uint64) *minidump.Dump {
	t.Helper()
	d, err := minidump.Parse(dumptest.Build(dumptest.Spec{
		ThreadID:  3,
		StackAddr: 0x1000,
		Stack:     dumptest.Words(stack...),
		Modules:   []dumptest.Module{{Name: `C:\Steam\Victoria 3\binaries\victoria3.exe`, Base: exeBase, Size: 0x100000}},
		Memory: []dumptest.Region{
			{Addr: 0x20000, Data: []byte("pm_one\x00")},
			{Addr: 0x30000, Data: []byte("gfx/two_art.dds\x00")},
			{Addr: 0x40000, Data: []byte("building_a\x00")},
			{Addr: 0x50000, Data: []byte("GetLawBeingEnacted\x00")},
			{Addr: 0x60000, Data: []byte("API_TOKEN=example-secret\x00")},
		},
		ExceptionCode: 0xC0000005,
		ExceptionAddr: addr,
		Params:        params,
	}))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRun(t *testing.T) {
	d := dump(t, []uint64{0, 0}, exeBase+0x1234, 0x20000, 0x30000, 0x40000, 0x50000, 0x60000)
	r, err := Run(d, testIndex(t))
	if err != nil {
		t.Fatal(err)
	}
	if want := "read of address 0x0 (null pointer) at victoria3.exe+0x1234"; r.Crash != want {
		t.Errorf("Crash = %q, want %q", r.Crash, want)
	}
	if r.Signature != "victoria3.exe+0x1234" {
		t.Errorf("Signature = %q", r.Signature)
	}
	// Mod Two: a file it alone ships (weight 2). Mod One: its own key (1) plus an
	// override of a base-game key (0.5).
	var names []string
	for _, s := range r.Suspects {
		names = append(names, s.Name)
	}
	if want := []string{"Mod Two", "Mod One"}; !slices.Equal(names, want) {
		t.Fatalf("suspects = %q, want %q", names, want)
	}
	if r.Suspects[1].Score != 1.5 {
		t.Errorf("Mod One score = %v, want 1.5", r.Suspects[1].Score)
	}
	if !slices.Equal(r.Interface, []string{"GetLawBeingEnacted"}) {
		t.Errorf("Interface = %q", r.Interface)
	}
	// Nothing that matches no game or mod content may reach the report.
	for _, s := range r.Suspects {
		for _, e := range s.Evidence {
			if e.Token == "API_TOKEN" || e.Token == "example-secret" {
				t.Error("unmatched stack text leaked into the report")
			}
		}
	}
}

func TestRunGarbageJumpGroupsByCaller(t *testing.T) {
	d := dump(t, []uint64{8, 0x4cddde87608}, 0x4cddde87608, 0x10, exeBase+0x30b2d)
	r, err := Run(d, testIndex(t))
	if err != nil {
		t.Fatal(err)
	}
	if want := "called from victoria3.exe+0x30b2d"; r.Signature != want {
		t.Errorf("Signature = %q, want %q", r.Signature, want)
	}
}
