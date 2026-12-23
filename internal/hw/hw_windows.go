// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package hw

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")

func detect(m *Machine) {
	var s struct {
		size, load                                                 uint32
		total, avail, totalPage, availPage, totalVirt, avVirt, ext uint64
	}
	s.size = uint32(unsafe.Sizeof(s))
	_, _, _ = kernel.NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&s)))
	m.RAM, m.Available = int64(s.total), int64(s.avail)
	m.Chip = os.Getenv("PROCESSOR_IDENTIFIER")
	b, err := exec.Command("nvidia-smi", "--query-gpu=memory.total", "--format=csv,noheader,nounits").Output()
	if err == nil {
		for l := range strings.Lines(string(b)) {
			n, _ := strconv.ParseInt(strings.TrimSpace(l), 10, 64)
			m.VRAM += n << 20
		}
	}
}

func free(dir string) int64 {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0
	}
	var n uint64
	_, _, _ = kernel.NewProc("GetDiskFreeSpaceExW").Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&n)), 0, 0)
	return int64(n)
}

func openDirect(path string, n int) (*os.File, []byte, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, nil, err
	}
	const noBuffering = 0x20000000
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, noBuffering, 0)
	if err != nil {
		return nil, nil, err
	}
	return os.NewFile(uintptr(h), path), aligned(n), nil
}
