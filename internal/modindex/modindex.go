// Package modindex finds the mods a crashed game had loaded and records which of
// them (or the base game) defines each script key, GUI name, localization key and file.
package modindex

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Source is the base game or one mod.
type Source struct {
	Name    string
	Dir     string
	Vanilla bool
}

type Index struct {
	Sources []Source
	defs    map[string][]int // key -> indexes into Sources, in load order
	files   map[string][]int // lower-cased file name -> indexes into Sources
	keys    []string         // sorted keys of defs, for prefix lookups
	gui     map[string]bool  // identifiers used in the base game's .gui files
}

// Locate maps the display names from meta.yml to mod folders under roots, using each
// folder's .metadata/metadata.json. Names that match no folder are returned as missing.
func Locate(names []string, roots []string) (found []Source, missing []string) {
	byName := map[string]string{}
	for _, root := range roots {
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			dir := filepath.Join(root, e.Name())
			b, err := os.ReadFile(filepath.Join(dir, ".metadata", "metadata.json"))
			if err != nil {
				continue
			}
			var meta struct{ Name string }
			if json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &meta) != nil {
				continue
			}
			if k := NormalizeName(meta.Name); byName[k] == "" {
				byName[k] = dir
			}
		}
	}
	for _, n := range names {
		if dir := byName[NormalizeName(n)]; dir != "" {
			found = append(found, Source{Name: n, Dir: dir})
		} else {
			missing = append(missing, n)
		}
	}
	return found, missing
}

var (
	bracketTag  = regexp.MustCompile(`\[[^\]]*\]|\([^)]*\d[^)]*\)`)
	versionWord = regexp.MustCompile(`\bv?\d+(\.\d+)+\b`)
	nonAlnum    = regexp.MustCompile(`[^\p{L}\p{N}]+`)
)

// NormalizeName folds the differences seen between a mod's name in meta.yml and in its
// metadata.json after an update: "[1.13]" tags, "| 1.13.11" suffixes, version numbers,
// quotes and punctuation.
func NormalizeName(s string) string {
	s = strings.ToLower(s)
	if i := strings.Index(s, "|"); i >= 0 {
		s = s[:i]
	}
	s = bracketTag.ReplaceAllString(s, " ")
	s = versionWord.ReplaceAllString(s, " ")
	return strings.TrimSpace(nonAlnum.ReplaceAllString(s, " "))
}

// Build indexes the base game and the mods, in load order.
func Build(gameDir string, mods []Source) *Index {
	sources := append([]Source{{Name: "Victoria 3 (base game)", Dir: gameDir, Vanilla: true}}, mods...)
	parts := make([]*sourceIndex, len(sources))
	var wg sync.WaitGroup
	for i, s := range sources {
		wg.Go(func() { parts[i] = indexSource(s) })
	}
	wg.Wait()

	ix := &Index{Sources: sources, defs: map[string][]int{}, files: map[string][]int{}, gui: parts[0].gui}
	for i, p := range parts {
		for k := range p.defs {
			ix.defs[k] = append(ix.defs[k], i)
		}
		for f := range p.files {
			ix.files[f] = append(ix.files[f], i)
		}
	}
	for k := range ix.defs {
		ix.keys = append(ix.keys, k)
	}
	sort.Strings(ix.keys)
	return ix
}

// Defined returns the sources that define key.
func (ix *Index) Defined(key string) []int { return ix.defs[key] }

// DefinedWithPrefix returns the sources that define any key starting with prefix.
func (ix *Index) DefinedWithPrefix(prefix string) []int {
	seen := map[int]bool{}
	var out []int
	for i := sort.SearchStrings(ix.keys, prefix); i < len(ix.keys) && strings.HasPrefix(ix.keys[i], prefix); i++ {
		for _, s := range ix.defs[ix.keys[i]] {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	sort.Ints(out)
	return out
}

// File returns the sources that ship a file with this name.
func (ix *Index) File(name string) []int { return ix.files[strings.ToLower(name)] }

// GUIWord reports whether the base game's interface files use this identifier.
func (ix *Index) GUIWord(w string) bool { return ix.gui[w] }

type sourceIndex struct {
	defs, files, gui map[string]bool
}

func indexSource(s Source) *sourceIndex {
	si := &sourceIndex{defs: map[string]bool{}, files: map[string]bool{}, gui: map[string]bool{}}
	filepath.WalkDir(s.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == ".metadata" {
				return filepath.SkipDir
			}
			return nil
		}
		si.files[strings.ToLower(d.Name())] = true
		rel, _ := filepath.Rel(s.Dir, path)
		rel = strings.ToLower(filepath.ToSlash(rel))
		top, _, _ := strings.Cut(rel, "/")
		ext := filepath.Ext(rel)
		switch {
		case (top == "common" || top == "events") && ext == ".txt":
			readInto(path, si.defs, topLevelKeys)
		case top == "gui" && ext == ".gui":
			readInto(path, si.defs, guiNames)
			if s.Vanilla {
				readInto(path, si.gui, bindingIdentifiers)
			}
		case top == "localization" && ext == ".yml" && strings.Contains(rel, "english"):
			readInto(path, si.defs, locKeys)
		}
		return nil
	})
	return si
}

func readInto(path string, set map[string]bool, extract func([]byte, func(string))) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	extract(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), func(k string) { set[k] = true })
}

var keyAtLineStart = regexp.MustCompile(`^\s*([A-Za-z_][\w.:\-]*)\s*=`)

// topLevelKeys reports the keys assigned at brace depth 0 of a script file: the names of
// buildings, production methods, events, scripted effects and so on. Override prefixes
// such as REPLACE: and INJECT: are dropped, so an override counts as defining the key.
func topLevelKeys(src []byte, add func(string)) {
	depth := 0
	for line := range bytes.SplitSeq(src, []byte("\n")) {
		line = stripComment(line)
		if depth == 0 {
			if m := keyAtLineStart.FindSubmatch(line); m != nil {
				k := string(m[1])
				if i := strings.LastIndexByte(k, ':'); i >= 0 {
					k = k[i+1:]
				}
				if k != "" {
					add(k)
				}
			}
		}
		inQuote := false
		for _, c := range line {
			switch {
			case c == '"':
				inQuote = !inQuote
			case inQuote:
			case c == '{':
				depth++
			case c == '}' && depth > 0:
				depth--
			}
		}
	}
}

func stripComment(line []byte) []byte {
	inQuote := false
	for i, c := range line {
		switch {
		case c == '"':
			inQuote = !inQuote
		case c == '#' && !inQuote:
			return line[:i]
		}
	}
	return line
}

var (
	guiDecl = regexp.MustCompile(`\b(?:type|types|template|local_template|block|blockoverride)\s+"?([A-Za-z_][\w.\-]*)`)
	guiName = regexp.MustCompile(`\bname\s*=\s*"([^"\s]+)"`)
	locKey  = regexp.MustCompile(`(?m)^\s*([A-Za-z0-9_][\w.\-]*):\d*\s*"`)
	binding = regexp.MustCompile(`\[[^\[\]"]*\]`)
	ident   = regexp.MustCompile(`[A-Za-z_]\w{4,}`)
)

func guiNames(src []byte, add func(string)) {
	for _, m := range guiDecl.FindAllSubmatch(src, -1) {
		add(string(m[1]))
	}
	for _, m := range guiName.FindAllSubmatch(src, -1) {
		add(string(m[1]))
	}
}

func locKeys(src []byte, add func(string)) {
	for _, m := range locKey.FindAllSubmatch(src, -1) {
		add(string(m[1]))
	}
}

// bindingIdentifiers collects the names used in GUI data bindings such as
// "[Law.GetName]" or "[ModifierBreakdown.GetTypeDescription]": the engine's interface
// functions, as opposed to the English words elsewhere in .gui files.
func bindingIdentifiers(src []byte, add func(string)) {
	for _, b := range binding.FindAll(src, -1) {
		for _, m := range ident.FindAll(b, -1) {
			add(string(m))
		}
	}
}
