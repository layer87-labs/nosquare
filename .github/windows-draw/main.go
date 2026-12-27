//go:build windows

// Temporary: how large the context of an exception is on this processor.
package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

func main() {
	k := syscall.NewLazyDLL("kernel32.dll")
	features, _, _ := k.NewProc("GetEnabledXStateFeatures").Call()
	for _, x := range []struct {
		name  string
		flags uintptr
	}{{"CONTEXT_ALL", 0x10001f}, {"CONTEXT_ALL|CONTEXT_XSTATE", 0x10005f}} {
		var size uint32
		k.NewProc("InitializeContext").Call(0, x.flags, 0, uintptr(unsafe.Pointer(&size)))
		fmt.Println(x.name, size, "bytes")
	}
	fmt.Printf("xstate features %#x (AVX %v, AVX-512 %v, AMX tiles %v); Go reserves 4096 bytes\n", features, features&4 != 0, features&0xe0 != 0, features&(1<<18) != 0)
}
