//go:build windows

package main

import (
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// decodeGBK converts GBK/CP936 bytes to a UTF-8 string using the OS code page
// tables. Returns the input unchanged (as UTF-8) if conversion fails.
func decodeGBK(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("MultiByteToWideChar")
	n, _, _ := proc.Call(
		936,                            // CodePage: GBK
		0,                              // dwFlags
		uintptr(unsafe.Pointer(&b[0])), // lpMultiByteStr
		uintptr(len(b)),                // cbMultiByte
		0,                              // lpWideCharStr (null = query length)
		0,                              // cchWideChar
	)
	if n == 0 {
		return string(b)
	}
	wide := make([]uint16, n)
	proc.Call(
		936, 0,
		uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)),
		uintptr(unsafe.Pointer(&wide[0])), n,
	)
	return string(utf16.Decode(wide))
}
