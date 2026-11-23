// Package minidump reads the parts of a Windows minidump that crash triage needs:
// the exception record, each thread's stack, the loaded modules and the captured memory.
//
// Layouts follow the MINIDUMP_* structures documented in minidumpapiset.h.
package minidump

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"sort"
	"time"
	"unicode/utf16"
)

const (
	signature = 0x504d444d // "MDMP"

	streamThreadList = 3
	streamModuleList = 4
	streamMemoryList = 5
	streamException  = 6

	threadSize = 48
	moduleSize = 108
	rangeSize  = 16
)

var le = binary.LittleEndian

type Dump struct {
	Time      time.Time
	Exception Exception
	Threads   []Thread
	Modules   []Module

	data   []byte
	ranges []memRange // sorted by start
}

type Exception struct {
	ThreadID uint32
	Code     uint32
	Address  uint64
	Params   []uint64
}

type Thread struct {
	ID         uint32
	StackStart uint64
	stackSize  uint32
}

type Module struct {
	Name string
	Base uint64
	Size uint32
}

type memRange struct {
	start uint64
	rva   uint32
	size  uint32
}

func Open(path string) (*Dump, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

func Parse(b []byte) (*Dump, error) {
	if len(b) < 32 || le.Uint32(b) != signature {
		return nil, errors.New("not a minidump (no MDMP signature)")
	}
	d := &Dump{data: b, Time: time.Unix(int64(le.Uint32(b[20:])), 0)}
	n, dirRVA := le.Uint32(b[8:]), le.Uint32(b[12:])
	haveException := false
	for i := uint32(0); i < n; i++ {
		e, err := d.slice(uint64(dirRVA)+uint64(i)*12, 12)
		if err != nil {
			return nil, fmt.Errorf("stream directory: %w", err)
		}
		typ := le.Uint32(e)
		s, err := d.slice(uint64(le.Uint32(e[8:])), uint64(le.Uint32(e[4:])))
		if err != nil {
			return nil, fmt.Errorf("stream %d: %w", typ, err)
		}
		switch typ {
		case streamThreadList:
			err = d.parseThreads(s)
		case streamModuleList:
			err = d.parseModules(s)
		case streamMemoryList:
			err = d.parseMemory(s)
		case streamException:
			err = d.parseException(s)
			haveException = err == nil
		}
		if err != nil {
			return nil, fmt.Errorf("stream %d: %w", typ, err)
		}
	}
	if !haveException {
		return nil, errors.New("minidump has no exception record")
	}
	sort.Slice(d.ranges, func(i, j int) bool { return d.ranges[i].start < d.ranges[j].start })
	return d, nil
}

func (d *Dump) slice(off, n uint64) ([]byte, error) {
	if off+n > uint64(len(d.data)) {
		return nil, fmt.Errorf("%d bytes at offset %#x run past the end of the file", n, off)
	}
	return d.data[off : off+n], nil
}

// table checks that a counted array of fixed-size records fits in s.
func table(s []byte, countSize, recSize int) (int, error) {
	if len(s) < countSize {
		return 0, errors.New("truncated")
	}
	count := int(le.Uint32(s))
	if countSize+count*recSize > len(s) {
		return 0, fmt.Errorf("%d records do not fit in %d bytes", count, len(s))
	}
	return count, nil
}

func (d *Dump) parseThreads(s []byte) error {
	count, err := table(s, 4, threadSize)
	if err != nil {
		return err
	}
	for i := 0; i < count; i++ {
		r := s[4+i*threadSize:]
		d.Threads = append(d.Threads, Thread{ID: le.Uint32(r), StackStart: le.Uint64(r[24:]), stackSize: le.Uint32(r[32:])})
	}
	return nil
}

func (d *Dump) parseModules(s []byte) error {
	count, err := table(s, 4, moduleSize)
	if err != nil {
		return err
	}
	for i := 0; i < count; i++ {
		r := s[4+i*moduleSize:]
		name, err := d.utf16String(le.Uint32(r[20:]))
		if err != nil {
			return fmt.Errorf("module %d name: %w", i, err)
		}
		d.Modules = append(d.Modules, Module{Name: name, Base: le.Uint64(r), Size: le.Uint32(r[8:])})
	}
	return nil
}

func (d *Dump) parseMemory(s []byte) error {
	count, err := table(s, 4, rangeSize)
	if err != nil {
		return err
	}
	for i := 0; i < count; i++ {
		r := s[4+i*rangeSize:]
		m := memRange{start: le.Uint64(r), size: le.Uint32(r[8:]), rva: le.Uint32(r[12:])}
		if _, err := d.slice(uint64(m.rva), uint64(m.size)); err != nil {
			return fmt.Errorf("memory range %#x: %w", m.start, err)
		}
		d.ranges = append(d.ranges, m)
	}
	return nil
}

func (d *Dump) parseException(s []byte) error {
	if len(s) < 160 {
		return errors.New("exception stream truncated")
	}
	n := min(int(le.Uint32(s[32:])), 15)
	e := Exception{ThreadID: le.Uint32(s), Code: le.Uint32(s[8:]), Address: le.Uint64(s[24:])}
	for i := 0; i < n; i++ {
		e.Params = append(e.Params, le.Uint64(s[40+8*i:]))
	}
	d.Exception = e
	return nil
}

// utf16String reads a MINIDUMP_STRING: a byte length followed by UTF-16LE text.
func (d *Dump) utf16String(rva uint32) (string, error) {
	h, err := d.slice(uint64(rva), 4)
	if err != nil {
		return "", err
	}
	b, err := d.slice(uint64(rva)+4, uint64(le.Uint32(h)))
	if err != nil {
		return "", err
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = le.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u)), nil
}

// Read returns up to n bytes of captured process memory starting at addr, or nil if
// the dump did not capture that address.
//
// Ranges can nest: dumps with indirectly referenced memory hold small chunks around
// pointers inside larger captured regions, so the nearest range starting at or below
// addr may end before it while an earlier, larger one covers it.
func (d *Dump) Read(addr uint64, n int) []byte {
	for i := sort.Search(len(d.ranges), func(i int) bool { return d.ranges[i].start > addr }) - 1; i >= 0; i-- {
		r := d.ranges[i]
		if off := addr - r.start; off < uint64(r.size) {
			end := min(uint64(r.size), off+uint64(n))
			return d.data[uint64(r.rva)+off : uint64(r.rva)+end]
		}
	}
	return nil
}

// Stack returns the thread's captured stack. It is read through the memory list, not
// the thread record's own file offset: Victoria 3's dumps leave that offset at 0.
func (d *Dump) Stack(t Thread) []byte {
	return d.Read(t.StackStart, int(t.stackSize))
}

func (d *Dump) Thread(id uint32) (Thread, bool) {
	for _, t := range d.Threads {
		if t.ID == id {
			return t, true
		}
	}
	return Thread{}, false
}

// ModuleAt returns the module whose image contains addr.
func (d *Dump) ModuleAt(addr uint64) (Module, bool) {
	for _, m := range d.Modules {
		if addr >= m.Base && addr < m.Base+uint64(m.Size) {
			return m, true
		}
	}
	return Module{}, false
}
