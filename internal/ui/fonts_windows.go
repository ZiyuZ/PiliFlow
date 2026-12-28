package ui

import (
	"syscall"
	"unsafe"

	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

// Query DirectWrite's regular face directly. Shaping a sample would also
// succeed for Latin-only fonts because the renderer falls back per glyph.
type dwriteObject struct{ vtable *[13]uintptr }

func (o *dwriteObject) release() {
	syscall.SyscallN(o.vtable[2], uintptr(unsafe.Pointer(o)))
}

func CJKFontFamilies() []string {
	create := windows.NewLazySystemDLL("dwrite.dll").NewProc("DWriteCreateFactory")
	iid := windows.GUID{Data1: 0xb859ee5a, Data2: 0xd838, Data3: 0x4b5b, Data4: [8]byte{0xa2, 0xe8, 0x1a, 0xdc, 0x7d, 0x93, 0xdb, 0x48}}
	var factory, collection *dwriteObject
	if hr, _, _ := create.Call(0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory))); int32(hr) < 0 {
		return nil
	}
	defer factory.release()
	// IDWriteFactory::GetSystemFontCollection
	if hr, _, _ := syscall.SyscallN(factory.vtable[3], uintptr(unsafe.Pointer(factory)), uintptr(unsafe.Pointer(&collection)), 0); int32(hr) < 0 {
		return nil
	}
	defer collection.release()
	var names []string
	for _, family := range ui.FontFamilies() {
		if collection.supportsCJK(family.Name) {
			names = append(names, family.Name)
		}
	}
	return names
}

func (collection *dwriteObject) supportsCJK(name string) bool {
	text, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return false
	}
	var index, exists uint32
	var family, font *dwriteObject
	// IDWriteFontCollection::FindFamilyName / GetFontFamily
	if hr, _, _ := syscall.SyscallN(collection.vtable[5], uintptr(unsafe.Pointer(collection)), uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(&index)), uintptr(unsafe.Pointer(&exists))); int32(hr) < 0 || exists == 0 {
		return false
	}
	if hr, _, _ := syscall.SyscallN(collection.vtable[4], uintptr(unsafe.Pointer(collection)), uintptr(index), uintptr(unsafe.Pointer(&family))); int32(hr) < 0 {
		return false
	}
	defer family.release()
	// IDWriteFontFamily::GetFirstMatchingFont (normal weight, stretch and style)
	if hr, _, _ := syscall.SyscallN(family.vtable[7], uintptr(unsafe.Pointer(family)), 400, 5, 0, uintptr(unsafe.Pointer(&font))); int32(hr) < 0 {
		return false
	}
	defer font.release()
	has := func(ch rune) bool {
		var present uint32
		hr, _, _ := syscall.SyscallN(font.vtable[12], uintptr(unsafe.Pointer(font)), uintptr(ch), uintptr(unsafe.Pointer(&present))) // IDWriteFont::HasCharacter
		return int32(hr) >= 0 && present != 0
	}
	return has('中') && has('文') || has('あ') && has('カ') || has('한') && has('글')
}
