package minidump_test

import (
	"bytes"
	"testing"

	"github.com/ayonitemib/vic3-crash-analyzer/internal/minidump"
	"github.com/ayonitemib/vic3-crash-analyzer/internal/minidump/dumptest"
)

const exeBase = 0x7ff600000000

func sample() dumptest.Spec {
	return dumptest.Spec{
		ThreadID:  7,
		StackAddr: 0x1000,
		Stack:     dumptest.Words(0x20010, exeBase+0x1234),
		Modules:   []dumptest.Module{{Name: `C:\game\binaries\victoria3.exe`, Base: exeBase, Size: 0x10000}},
		Memory: []dumptest.Region{
			{Addr: 0x20000, Data: bytes.Repeat([]byte("A"), 0x100)},
			{Addr: 0x20008, Data: []byte("tiny")}, // nested inside the region above
		},
		ExceptionCode: 0xC0000005,
		ExceptionAddr: exeBase + 0x1234,
		Params:        []uint64{0, 0},
		Time:          1700000000,
	}
}

func parse(t *testing.T, s dumptest.Spec) *minidump.Dump {
	t.Helper()
	d, err := minidump.Parse(dumptest.Build(s))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestParse(t *testing.T) {
	d := parse(t, sample())
	e := d.Exception
	if e.ThreadID != 7 || e.Code != 0xC0000005 || e.Address != exeBase+0x1234 || len(e.Params) != 2 {
		t.Errorf("exception = %+v", e)
	}
	if len(d.Modules) != 1 || d.Modules[0].Name != `C:\game\binaries\victoria3.exe` || d.Modules[0].Base != exeBase {
		t.Errorf("modules = %+v", d.Modules)
	}
	if d.Time.Unix() != 1700000000 {
		t.Errorf("time = %v", d.Time)
	}
}

// Victoria 3 leaves the thread record's stack offset at 0; the stack must come from
// the memory list, not from the start of the file.
func TestStackIsReadThroughMemoryList(t *testing.T) {
	s := sample()
	d := parse(t, s)
	th, ok := d.Thread(7)
	if !ok {
		t.Fatal("thread 7 missing")
	}
	if got := d.Stack(th); !bytes.Equal(got, s.Stack) {
		t.Errorf("stack = %x, want %x", got, s.Stack)
	}
}

func TestReadNestedRanges(t *testing.T) {
	d := parse(t, sample())
	// 0x20010 lies past the nested 4-byte chunk at 0x20008 but inside the 0x20000 region.
	if got := string(d.Read(0x20010, 4)); got != "AAAA" {
		t.Errorf("Read(0x20010) = %q, want AAAA", got)
	}
	if got := len(d.Read(0x200fe, 10)); got != 2 {
		t.Errorf("Read at a range's end returned %d bytes, want 2", got)
	}
	if got := d.Read(0x30000, 4); got != nil {
		t.Errorf("Read of uncaptured memory = %q, want nil", got)
	}
}

func TestModuleAt(t *testing.T) {
	d := parse(t, sample())
	if _, ok := d.ModuleAt(exeBase + 0xffff); !ok {
		t.Error("last byte of the image not found")
	}
	if _, ok := d.ModuleAt(exeBase + 0x10000); ok {
		t.Error("address past the image reported inside it")
	}
}

func TestParseRejectsBadInput(t *testing.T) {
	good := dumptest.Build(sample())
	bad := append([]byte("XXXX"), good[4:]...)
	for name, b := range map[string][]byte{
		"signature": bad,
		"truncated": good[:40],
		"empty":     nil,
	} {
		if _, err := minidump.Parse(b); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
