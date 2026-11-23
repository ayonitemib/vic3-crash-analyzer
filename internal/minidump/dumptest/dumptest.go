// Package dumptest writes small synthetic minidumps for tests. Real crash dumps hold
// process memory (environment variables, paths, keys) and never go in the repository.
package dumptest

import (
	"encoding/binary"
	"unicode/utf16"
)

type Module struct {
	Name string
	Base uint64
	Size uint32
}

type Region struct {
	Addr uint64
	Data []byte
}

type Spec struct {
	ThreadID      uint32
	StackAddr     uint64
	Stack         []byte
	Modules       []Module
	Memory        []Region // besides the stack; may overlap
	ExceptionCode uint32
	ExceptionAddr uint64
	Params        []uint64
	Time          uint32
}

// Build lays the dump out the way Victoria 3 writes it: the thread record's stack
// offset is 0 and the stack bytes live only in the memory list.
func Build(s Spec) []byte {
	var blob []byte
	le := binary.LittleEndian
	const header, dirEntry, streams = 32, 12, 4
	dataStart := uint32(header + streams*dirEntry)

	put := func(b []byte) uint32 {
		rva := dataStart + uint32(len(blob))
		blob = append(blob, b...)
		return rva
	}

	threads := make([]byte, 4+48)
	le.PutUint32(threads, 1)
	le.PutUint32(threads[4:], s.ThreadID)
	le.PutUint64(threads[4+24:], s.StackAddr)
	le.PutUint32(threads[4+32:], uint32(len(s.Stack)))
	threadsRVA := put(threads)

	mods := make([]byte, 4+108*len(s.Modules))
	le.PutUint32(mods, uint32(len(s.Modules)))
	modsRVA := put(mods)
	for i, m := range s.Modules {
		name := utf16.Encode([]rune(m.Name))
		str := make([]byte, 4+2*len(name))
		le.PutUint32(str, uint32(2*len(name)))
		for j, c := range name {
			le.PutUint16(str[4+2*j:], c)
		}
		nameRVA := put(str)
		r := blob[modsRVA-dataStart+4+uint32(108*i):]
		le.PutUint64(r, m.Base)
		le.PutUint32(r[8:], m.Size)
		le.PutUint32(r[20:], nameRVA)
	}

	regions := append([]Region{{Addr: s.StackAddr, Data: s.Stack}}, s.Memory...)
	mem := make([]byte, 4+16*len(regions))
	le.PutUint32(mem, uint32(len(regions)))
	memRVA := put(mem)
	for i, r := range regions {
		rva := put(r.Data)
		d := blob[memRVA-dataStart+4+uint32(16*i):]
		le.PutUint64(d, r.Addr)
		le.PutUint32(d[8:], uint32(len(r.Data)))
		le.PutUint32(d[12:], rva)
	}

	exc := make([]byte, 168)
	le.PutUint32(exc, s.ThreadID)
	le.PutUint32(exc[8:], s.ExceptionCode)
	le.PutUint64(exc[24:], s.ExceptionAddr)
	le.PutUint32(exc[32:], uint32(len(s.Params)))
	for i, p := range s.Params {
		le.PutUint64(exc[40+8*i:], p)
	}
	excRVA := put(exc)

	out := make([]byte, dataStart)
	le.PutUint32(out, 0x504d444d)
	le.PutUint32(out[4:], 0xa793)
	le.PutUint32(out[8:], streams)
	le.PutUint32(out[12:], header)
	le.PutUint32(out[20:], s.Time)
	for i, st := range []struct{ typ, rva, size uint32 }{
		{3, threadsRVA, uint32(len(threads))},
		{4, modsRVA, uint32(len(mods))},
		{5, memRVA, uint32(len(mem))},
		{6, excRVA, uint32(len(exc))},
	} {
		e := out[header+dirEntry*i:]
		le.PutUint32(e, st.typ)
		le.PutUint32(e[4:], st.size)
		le.PutUint32(e[8:], st.rva)
	}
	return append(out, blob...)
}

// Words packs 8-byte little-endian values, for building stacks.
func Words(ws ...uint64) []byte {
	b := make([]byte, 8*len(ws))
	for i, w := range ws {
		binary.LittleEndian.PutUint64(b[8*i:], w)
	}
	return b
}

// UTF16 encodes s as UTF-16LE with a terminating NUL.
func UTF16(s string) []byte {
	u := utf16.Encode([]rune(s + "\x00"))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return b
}
