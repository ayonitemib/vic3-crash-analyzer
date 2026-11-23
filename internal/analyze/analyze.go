// Package analyze turns a crash dump plus a mod index into a report: what kind of
// crash it was, and which mods' content the crashed thread was using.
package analyze

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/ayonitemib/vic3-crash-analyzer/internal/minidump"
	"github.com/ayonitemib/vic3-crash-analyzer/internal/modindex"
	"github.com/ayonitemib/vic3-crash-analyzer/internal/stackscan"
)

const gameExe = "victoria3.exe"

type Report struct {
	Crash     string // e.g. "read of address 0x0 (null pointer) at victoria3.exe+0x1604877"
	Signature string // groups dumps that crashed at the same place
	Suspects  []Suspect
	Vanilla   []string // base-game keys on the stack that no mod redefines
	Interface []string // base-game interface identifiers on the stack
}

type Suspect struct {
	Name     string
	Score    float64
	Evidence []Evidence
}

type Evidence struct {
	Token      string
	File       bool     // token is a file name this mod ships
	SharedWith []string // other mods that define or ship the same thing
	Overrides  bool     // the base game defines it too; this mod overrides it
}

// Matches below this length are mostly noise ("Time", "Task").
const minToken = 5

var token = regexp.MustCompile(`[A-Za-z_][\w.\-]*`)

func Run(d *minidump.Dump, ix *modindex.Index) (Report, error) {
	t, ok := d.Thread(d.Exception.ThreadID)
	if !ok {
		return Report{}, fmt.Errorf("crashing thread %d is not in the dump", d.Exception.ThreadID)
	}
	stack := d.Stack(t)
	r := Report{}
	r.Crash, r.Signature = describe(d, stack)

	suspects := map[int]*Suspect{}
	seen := map[string]bool{}
	for _, s := range stackscan.Strings(d, stack) {
		for _, tok := range candidates(s) {
			if seen[tok] {
				continue
			}
			seen[tok] = true
			owners, isFile := lookup(ix, tok)
			if owners == nil {
				if ix.GUIWord(tok) {
					r.Interface = append(r.Interface, tok)
				}
				continue
			}
			vanilla := owners[0] == 0 // sources are in load order; 0 is the base game
			mods := owners
			if vanilla {
				mods = owners[1:]
			}
			if len(mods) == 0 {
				r.Vanilla = append(r.Vanilla, tok)
				continue
			}
			w := 1.0
			if isFile {
				w = 2
			}
			if vanilla {
				w /= 2
			}
			w /= float64(len(mods))
			for _, m := range mods {
				sp := suspects[m]
				if sp == nil {
					sp = &Suspect{Name: ix.Sources[m].Name}
					suspects[m] = sp
				}
				sp.Score += w
				sp.Evidence = append(sp.Evidence, Evidence{Token: tok, File: isFile, Overrides: vanilla, SharedWith: names(ix, mods, m)})
			}
		}
	}
	for _, s := range suspects {
		r.Suspects = append(r.Suspects, *s)
	}
	sort.SliceStable(r.Suspects, func(i, j int) bool {
		if r.Suspects[i].Score != r.Suspects[j].Score {
			return r.Suspects[i].Score > r.Suspects[j].Score
		}
		return r.Suspects[i].Name < r.Suspects[j].Name
	})
	return r, nil
}

// candidates splits a stack string into the identifiers worth looking up:
// "GetStateRegion('STATE_SHAN_STATES').GetName" -> GetStateRegion, STATE_SHAN_STATES, GetName.
// Dotted tokens are kept whole too, for event ids ("kts.5") and file names.
//
// Of a path only the file name counts; its folders ("common", "Victoria 3") match
// everything. In text with spaces only identifier-shaped tokens count, so English words
// in tooltips and error messages ("effect", "count") do not match script keys.
func candidates(s string) []string {
	if i := strings.LastIndexAny(s, `/\`); i >= 0 {
		s = s[i+1:]
	}
	prose := strings.ContainsAny(s, " \t")
	var out []string
	for _, t := range token.FindAllString(s, -1) {
		t = strings.TrimRight(t, ".-")
		if prose && !strings.ContainsAny(t, "_.") {
			continue
		}
		if len(t) >= minToken {
			out = append(out, t)
		}
		if strings.Contains(t, ".") {
			for p := range strings.SplitSeq(t, ".") {
				if len(p) >= minToken {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

// lookup finds who defines tok. A token ending in "_" is a prefix the game was
// building a name from ("com_progress_bar_"), so it matches keys that start with it.
func lookup(ix *modindex.Index, tok string) (owners []int, isFile bool) {
	if o := ix.Defined(tok); o != nil {
		return o, false
	}
	if strings.HasSuffix(tok, "_") {
		if o := ix.DefinedWithPrefix(tok); o != nil {
			return o, false
		}
	}
	if strings.Contains(tok, ".") {
		if o := ix.File(tok); o != nil {
			return o, true
		}
	}
	return nil, false
}

func names(ix *modindex.Index, mods []int, except int) []string {
	var out []string
	for _, m := range mods {
		if m != except {
			out = append(out, ix.Sources[m].Name)
		}
	}
	return out
}

var exceptionNames = map[uint32]string{
	0xC0000005: "access violation",
	0xC00000FD: "stack overflow",
	0xC0000409: "fail-fast (stack buffer overrun)",
	0xC000001D: "illegal instruction",
	0xC0000094: "integer divide by zero",
	0x80000003: "breakpoint",
	0xE06D7363: "unhandled C++ exception",
}

// describe says what the faulting instruction did and where, and builds the signature
// used to group dumps of the same crash.
func describe(d *minidump.Dump, stack []byte) (crash, signature string) {
	e := d.Exception
	what := exceptionNames[e.Code]
	if what == "" {
		what = fmt.Sprintf("exception %#x", e.Code)
	}
	if e.Code == 0xC0000005 && len(e.Params) >= 2 {
		addr := fmt.Sprintf("%#x", e.Params[1])
		if e.Params[1] < 0x10000 {
			addr += " (null pointer)"
		}
		switch e.Params[0] {
		case 0:
			what = "read of address " + addr
		case 1:
			what = "write to address " + addr
		case 8:
			what = "jump to non-code address " + addr + " (corrupted pointer)"
		}
	}
	if m, ok := d.ModuleAt(e.Address); ok {
		site := fmt.Sprintf("%s+%#x", baseName(m.Name), e.Address-m.Base)
		return what + " at " + site, site
	}
	for _, m := range d.Modules {
		if strings.EqualFold(baseName(m.Name), gameExe) {
			if ret, ok := stackscan.FirstReturnInto(m, stack); ok {
				site := fmt.Sprintf("%s+%#x", gameExe, ret-m.Base)
				return what + ", called from " + site, "called from " + site
			}
		}
	}
	return what, fmt.Sprintf("%#x", e.Address)
}

func baseName(p string) string {
	return p[strings.LastIndexAny(p, `\/`)+1:]
}
