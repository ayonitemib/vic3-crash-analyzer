package stackscan_test

import (
	"slices"
	"testing"

	"github.com/ayonitemib/vic3-crash-analyzer/internal/minidump"
	"github.com/ayonitemib/vic3-crash-analyzer/internal/minidump/dumptest"
	"github.com/ayonitemib/vic3-crash-analyzer/internal/stackscan"
)

const exeBase = 0x7ff600000000

func TestStrings(t *testing.T) {
	spec := dumptest.Spec{
		ThreadID:  1,
		StackAddr: 0x1000,
		Stack: dumptest.Words(
			0x20000,       // ASCII
			0x5,           // small integer
			0x30000,       // UTF-16
			0x20000,       // same string again
			exeBase+0x100, // into the exe image: skipped even though captured
			0x40000,       // binary data
			0x90000,       // not captured
		),
		Modules: []dumptest.Module{{Name: "victoria3.exe", Base: exeBase, Size: 0x1000}},
		Memory: []dumptest.Region{
			{Addr: 0x20000, Data: []byte("pm_test_method\x00junk")},
			{Addr: 0x30000, Data: dumptest.UTF16("GetName")},
			{Addr: 0x40000, Data: []byte{0x01, 0x02, 0x03, 0x04, 0x05}},
			{Addr: exeBase + 0x100, Data: []byte("engine_constant")},
		},
		ExceptionCode: 0xC0000005,
	}
	d, err := minidump.Parse(dumptest.Build(spec))
	if err != nil {
		t.Fatal(err)
	}
	th, _ := d.Thread(1)
	got := stackscan.Strings(d, d.Stack(th))
	if want := []string{"pm_test_method", "GetName"}; !slices.Equal(got, want) {
		t.Errorf("Strings = %q, want %q", got, want)
	}

	ret, ok := stackscan.FirstReturnInto(d.Modules[0], d.Stack(th))
	if !ok || ret != exeBase+0x100 {
		t.Errorf("FirstReturnInto = %#x, %v", ret, ok)
	}
}
