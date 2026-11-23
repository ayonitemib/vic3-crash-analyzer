// Package stackscan recovers what a crashed thread was working on when the game ships
// without symbols: every 8-byte word on its stack that points at captured text.
//
// Script keys, GUI function names and file paths in use at the time of the crash sit
// on the heap, and the stack holds pointers to them.
package stackscan

import (
	"encoding/binary"
	"regexp"

	"github.com/ayonitemib/vic3-crash-analyzer/internal/minidump"
)

const maxLen = 200

var (
	ascii   = regexp.MustCompile(`^[\x20-\x7e]{4,200}`)
	utf16le = regexp.MustCompile(`^(?:[\x20-\x7e]\x00){4,200}`)
)

// Strings returns each distinct string the stack words point to, in stack order.
// Pointers into loaded module images are skipped: those are engine and system
// constants, never mod content.
func Strings(d *minidump.Dump, stack []byte) []string {
	seen := map[string]bool{}
	var out []string
	for i := 0; i+8 <= len(stack); i += 8 {
		w := binary.LittleEndian.Uint64(stack[i:])
		if w < 0x10000 {
			continue
		}
		if _, inModule := d.ModuleAt(w); inModule {
			continue
		}
		s := textAt(d.Read(w, 2*maxLen))
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// FirstReturnInto returns the first stack word that points into m's image: the
// nearest saved return address into that module, used to group crashes whose
// faulting address is a garbage jump target.
func FirstReturnInto(m minidump.Module, stack []byte) (uint64, bool) {
	for i := 0; i+8 <= len(stack); i += 8 {
		w := binary.LittleEndian.Uint64(stack[i:])
		if w >= m.Base && w < m.Base+uint64(m.Size) {
			return w, true
		}
	}
	return 0, false
}

func textAt(b []byte) string {
	if m := ascii.Find(b); m != nil {
		return string(m)
	}
	if m := utf16le.Find(b); m != nil {
		r := make([]byte, len(m)/2)
		for i := range r {
			r[i] = m[2*i]
		}
		return string(r)
	}
	return ""
}
