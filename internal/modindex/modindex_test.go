package modindex

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestNormalizeName(t *testing.T) {
	// Pairs seen between meta.yml at crash time and metadata.json after a mod update.
	same := [][2]string{
		{"[1.13] Community Mod Framework", "[1.15] Community Mod Framework"},
		{"Make basic company great again! | 1.13.11", "Make basic company great again!"},
		{"Better Decrees 1.13", "Better Decrees 1.15"},
		{"Map Pattern: Solid Occupation Color", "map pattern solid occupation color"},
		{"Formables (1.13 compatible)", "Formables"},
	}
	for _, p := range same {
		if a, b := NormalizeName(p[0]), NormalizeName(p[1]); a != b {
			t.Errorf("%q -> %q but %q -> %q", p[0], a, p[1], b)
		}
	}
	if NormalizeName("Robot Labour") == NormalizeName("Robot Labour Addon") {
		t.Error("different mods normalize to the same name")
	}
}

func TestTopLevelKeys(t *testing.T) {
	src := []byte(`# building_commented = {
building_a = {
	nested_key = { deeper = yes }
	text = "a } brace in a string"
}
REPLACE:building_b = { }
pm_c = { # a { in a comment
}
namespace.12 = {
	option = { }
}
`)
	var got []string
	topLevelKeys(src, func(k string) { got = append(got, k) })
	if want := []string{"building_a", "building_b", "pm_c", "namespace.12"}; !slices.Equal(got, want) {
		t.Errorf("keys = %q, want %q", got, want)
	}
}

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

func TestLocateAndBuild(t *testing.T) {
	tmp := t.TempDir()
	game, workshop, local := filepath.Join(tmp, "game"), filepath.Join(tmp, "workshop"), filepath.Join(tmp, "mod")
	writeTree(t, game, map[string]string{
		"common/buildings/00_buildings.txt":       "building_a = {\n}\n",
		"gui/law.gui":                             "type law_window = window {\n\ttext = \"[Law.GetName]\"\n}\n",
		"localization/english/laws_l_english.yml": "l_english:\n law_a: \"Law A\"\n",
		"localization/french/laws_l_french.yml":   "l_french:\n law_fr_only: \"Loi\"\n",
	})
	writeTree(t, workshop, map[string]string{
		"111/.metadata/metadata.json":          `{"name": "[1.15] Mod One"}`,
		"111/common/production_methods/pm.txt": "pm_one = {\n}\nREPLACE:building_a = {\n}\n",
		"111/gui/bars.gui":                     "types bars {\n\ttype com_bar_wide = widget {}\n}\n",
	})
	writeTree(t, local, map[string]string{
		"two/.metadata/metadata.json": "\xef\xbb\xbf{\"name\": \"Mod Two\"}",
		"two/gfx/mod2_art.dds":        "",
	})

	mods, missing := Locate([]string{"[1.13] Mod One", "Mod Two", "Gone Mod"}, []string{local, workshop})
	if len(mods) != 2 || mods[0].Name != "[1.13] Mod One" || mods[1].Dir != filepath.Join(local, "two") {
		t.Fatalf("found = %+v", mods)
	}
	if !slices.Equal(missing, []string{"Gone Mod"}) {
		t.Errorf("missing = %q", missing)
	}

	cacheDir := t.TempDir()
	runs := []struct {
		name  string
		cache *Cache
	}{{"no cache", nil}, {"first cached run", NewCache(cacheDir)}, {"loaded from disk", NewCache(cacheDir)}}
	for _, run := range runs {
		ix := Build(game, mods, run.cache)
		checks := map[string][]int{
			"building_a": ix.Defined("building_a"),
			"pm_one":     ix.Defined("pm_one"),
			"law_a":      ix.Defined("law_a"),
			"law_window": ix.Defined("law_window"),
			"com_bar_":   ix.DefinedWithPrefix("com_bar_"),
			"dds":        ix.File("MOD2_ART.dds"),
		}
		want := map[string][]int{
			"building_a": {0, 1},
			"pm_one":     {1},
			"law_a":      {0},
			"law_window": {0},
			"com_bar_":   {1},
			"dds":        {2},
		}
		for k, w := range want {
			if !slices.Equal(checks[k], w) {
				t.Errorf("%s: %s: sources %v, want %v", run.name, k, checks[k], w)
			}
		}
		if ix.Defined("law_fr_only") != nil {
			t.Errorf("%s: non-English localization was indexed", run.name)
		}
		if !ix.GUIWord("GetName") || ix.GUIWord("window") {
			t.Errorf("%s: GUI words should come from [bindings] only", run.name)
		}
	}
}

func TestCacheRereadsOnlyChangedSources(t *testing.T) {
	tmp := t.TempDir()
	game, mod := filepath.Join(tmp, "game"), filepath.Join(tmp, "mod")
	writeTree(t, game, map[string]string{"common/b.txt": "building_a = {\n}\n"})
	writeTree(t, mod, map[string]string{"common/pm.txt": "pm_old = {\n}\n"})
	pm := filepath.Join(mod, "common", "pm.txt")
	mods := []Source{{Name: "Mod", Dir: mod}}
	cacheDir := t.TempDir()
	if Build(game, mods, NewCache(cacheDir)).Defined("pm_old") == nil {
		t.Fatal("pm_old not indexed")
	}

	// Same size and modification time hide this edit from the fingerprint, so still seeing
	// pm_old proves the index came from the cache and the mod was not read again.
	info, err := os.Stat(pm)
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, mod, map[string]string{"common/pm.txt": "pm_new = {\n}\n"})
	if err := os.Chtimes(pm, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if ix := Build(game, mods, NewCache(cacheDir)); ix.Defined("pm_old") == nil || ix.Defined("pm_new") != nil {
		t.Error("unchanged files: the mod was read again instead of loaded from the cache")
	}

	writeTree(t, mod, map[string]string{"common/pm.txt": "pm_newer = {\n}\n"})
	if ix := Build(game, mods, NewCache(cacheDir)); ix.Defined("pm_newer") == nil || ix.Defined("pm_old") != nil {
		t.Error("changed file: the cached index was used instead of reading the mod again")
	}
}
