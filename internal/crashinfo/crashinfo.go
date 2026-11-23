// Package crashinfo reads the meta.yml that Victoria 3 writes next to each minidump.
package crashinfo

import (
	"bufio"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

type Meta struct {
	GameVersion string
	Mods        []string // display names, in load order
}

func Load(path string) (Meta, error) {
	f, err := os.Open(path)
	if err != nil {
		return Meta{}, err
	}
	defer f.Close()
	return Parse(f)
}

// Parse reads the flat "Key: value" lines of meta.yml. Mods appear as Mod_1..Mod_N.
func Parse(r io.Reader) (Meta, error) {
	var m Meta
	mods := map[int]string{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		key, val, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		key, val = strings.TrimSpace(key), strings.Trim(strings.TrimSpace(val), `"`)
		switch {
		case key == "AppVersion":
			m.GameVersion = val
		case strings.HasPrefix(key, "Mod_"):
			if n, err := strconv.Atoi(key[4:]); err == nil {
				mods[n] = val
			}
		}
	}
	order := make([]int, 0, len(mods))
	for n := range mods {
		order = append(order, n)
	}
	sort.Ints(order)
	for _, n := range order {
		m.Mods = append(m.Mods, mods[n])
	}
	return m, sc.Err()
}
