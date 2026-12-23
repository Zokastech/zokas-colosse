// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package hw

import (
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

func out(name string, args ...string) string {
	b, _ := exec.Command(name, args...).Output()
	return strings.TrimSpace(string(b))
}

var rePages = regexp.MustCompile(`(?m)^Pages (free|inactive|speculative|purgeable):\s+(\d+)`)

func detect(m *Machine) {
	m.Chip = out("/usr/sbin/sysctl", "-n", "machdep.cpu.brand_string")
	m.RAM, _ = strconv.ParseInt(out("/usr/sbin/sysctl", "-n", "hw.memsize"), 10, 64)
	page := int64(os.Getpagesize())
	for _, x := range rePages.FindAllStringSubmatch(out("/usr/bin/vm_stat"), -1) {
		n, _ := strconv.ParseInt(x[2], 10, 64)
		m.Available += n * page
	}
	m.Available = min(m.Available, m.RAM)
}

func free(dir string) int64 {
	var s syscall.Statfs_t
	if syscall.Statfs(dir, &s) != nil {
		return 0
	}
	return int64(s.Bavail) * int64(s.Bsize)
}

func openDirect(path string, n int) (*os.File, []byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	const fNoCache = 48
	_, _, _ = syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), fNoCache, 1)
	return f, aligned(n), nil
}
