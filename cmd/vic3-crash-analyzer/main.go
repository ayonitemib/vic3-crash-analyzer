// Command vic3-crash-analyzer reads Victoria 3 crash dumps and lists the mods whose
// content the crashed thread was using.
package main

import (
	"cmp"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ayonitemib/vic3-crash-analyzer/internal/analyze"
	"github.com/ayonitemib/vic3-crash-analyzer/internal/crashinfo"
	"github.com/ayonitemib/vic3-crash-analyzer/internal/minidump"
	"github.com/ayonitemib/vic3-crash-analyzer/internal/modindex"
	"github.com/ayonitemib/vic3-crash-analyzer/internal/paths"
)

const (
	maxSuspects = 5
	maxEvidence = 4
	maxShared   = 3
	maxListed   = 8
)

func main() {
	gameDir := flag.String("game", "", "Victoria 3 game folder (.../Victoria 3/game); found through Steam by default")
	workshopDir := flag.String("workshop", "", "Victoria 3 workshop folder (.../workshop/content/529340); found through Steam by default")
	modDir := flag.String("mods", "", "local mod folder; default <Documents>/Paradox Interactive/Victoria 3/mod")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: vic3-crash-analyzer [flags] [crash-folder ...]\n\n"+
			"With no folders, analyses every folder in <Documents>/Paradox Interactive/Victoria 3/crashes, newest first.")
		flag.PrintDefaults()
	}
	flag.Parse()
	err := run(os.Stdout, flag.Args(), *gameDir, *workshopDir, *modDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
	}
	waitIfOwnConsole()
	if err != nil {
		os.Exit(1)
	}
}

func run(w io.Writer, folders []string, gameDir, workshopDir, modDir string) error {
	if gameDir == "" || workshopDir == "" {
		g, ws, err := paths.Game()
		if err != nil {
			return err
		}
		gameDir = cmp.Or(gameDir, g)
		workshopDir = cmp.Or(workshopDir, ws)
	}
	if modDir == "" || len(folders) == 0 {
		user, err := paths.UserDir()
		if err != nil {
			return err
		}
		modDir = cmp.Or(modDir, filepath.Join(user, "mod"))
		if len(folders) == 0 {
			if folders, err = crashFolders(filepath.Join(user, "crashes")); err != nil {
				return err
			}
		}
	}

	indexes := map[string]*modindex.Index{} // one per distinct mod list
	cache := modindex.NewCache(cacheDir())
	bySignature := map[string][]string{}
	for _, f := range folders {
		sig, err := analyzeFolder(w, f, gameDir, []string{modDir, workshopDir}, indexes, cache)
		if err != nil {
			fmt.Fprintf(w, "%s: %v\n\n", filepath.Base(f), err)
			continue
		}
		bySignature[sig] = append(bySignature[sig], filepath.Base(f))
	}

	var repeats []string
	for sig, fs := range bySignature {
		if len(fs) > 1 {
			repeats = append(repeats, fmt.Sprintf("  %s: %s", sig, strings.Join(fs, ", ")))
		}
	}
	if len(repeats) > 0 {
		sort.Strings(repeats)
		fmt.Fprintln(w, "Same crash site in several dumps (likely one bug):")
		fmt.Fprintln(w, strings.Join(repeats, "\n"))
	}
	return nil
}

// cacheDir is where mod indexes are kept between runs; "" if the system has no cache folder.
func cacheDir() string {
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "vic3-crash-analyzer")
}

func analyzeFolder(w io.Writer, folder, gameDir string, modRoots []string, indexes map[string]*modindex.Index, cache *modindex.Cache) (string, error) {
	meta, err := crashinfo.Load(filepath.Join(folder, "meta.yml"))
	if err != nil {
		return "", err
	}
	d, err := minidump.Open(filepath.Join(folder, "minidump.dmp"))
	if err != nil {
		return "", err
	}
	mods, missing := modindex.Locate(meta.Mods, modRoots)
	key := strings.Join(meta.Mods, "\x00")
	ix := indexes[key]
	if ix == nil {
		fmt.Fprintf(os.Stderr, "Indexing the base game and %d mods (the first run is the slowest)...\n", len(mods))
		ix = modindex.Build(gameDir, mods, cache)
		indexes[key] = ix
	}
	r, err := analyze.Run(d, ix)
	if err != nil {
		return "", err
	}

	fmt.Fprintf(w, "%s  (%s, Victoria 3 %s, %d mods)\n", filepath.Base(folder), d.Time.Format("2006-01-02 15:04"), meta.GameVersion, len(meta.Mods))
	fmt.Fprintf(w, "  Crash: %s\n", r.Crash)
	if len(r.Suspects) == 0 {
		fmt.Fprintln(w, "  No mod content on the crashed thread's stack.")
	} else {
		fmt.Fprintln(w, "  Mods whose content the crashed thread was using, strongest evidence first:")
		for i, s := range r.Suspects[:min(len(r.Suspects), maxSuspects)] {
			fmt.Fprintf(w, "    %d. %s: %s\n", i+1, s.Name, evidence(s.Evidence))
		}
		if extra := len(r.Suspects) - maxSuspects; extra > 0 {
			fmt.Fprintf(w, "    (%d more with weaker evidence)\n", extra)
		}
	}
	if len(r.Vanilla) > 0 {
		fmt.Fprintf(w, "  Base-game content: %s\n", list(r.Vanilla, maxListed))
	}
	if len(r.Interface) > 0 {
		fmt.Fprintf(w, "  Interface functions: %s\n", list(r.Interface, maxListed))
	}
	if len(missing) > 0 {
		fmt.Fprintf(w, "  Not found on disk, so not checked: %s\n", list(missing, maxListed))
	}
	fmt.Fprintln(w)
	return r.Signature, nil
}

func evidence(es []analyze.Evidence) string {
	var parts []string
	for _, e := range es[:min(len(es), maxEvidence)] {
		p := e.Token
		if e.File {
			p = "file " + p
		}
		if e.Overrides {
			p += " (overrides base game)"
		}
		if len(e.SharedWith) > 0 {
			p += " (also in " + list(e.SharedWith, maxShared) + ")"
		}
		parts = append(parts, p)
	}
	if extra := len(es) - maxEvidence; extra > 0 {
		parts = append(parts, fmt.Sprintf("+%d more", extra))
	}
	return strings.Join(parts, "; ")
}

func list(xs []string, n int) string {
	if len(xs) <= n {
		return strings.Join(xs, ", ")
	}
	return fmt.Sprintf("%s +%d more", strings.Join(xs[:n], ", "), len(xs)-n)
}

// crashFolders returns the crash folders in dir, newest first.
func crashFolders(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(dir, e.Name(), "minidump.dmp")); err == nil {
				out = append(out, filepath.Join(dir, e.Name()))
			}
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out))) // names embed the date
	return out, nil
}
