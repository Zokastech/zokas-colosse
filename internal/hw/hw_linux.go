// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package hw

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func detect(m *Machine) {
	b, _ := os.ReadFile("/proc/meminfo")
	for l := range strings.Lines(string(b)) {
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		n, _ := strconv.ParseInt(f[1], 10, 64)
		switch f[0] {
		case "MemTotal:":
			m.RAM = n << 10
		case "MemAvailable:":
			m.Available = n << 10
		}
	}
	// Dans un conteneur, sa limite compte plus que la mémoire de la machine.
	if b, err := os.ReadFile("/sys/fs/cgroup/memory.max"); err == nil {
		if n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil && n > 0 && n < m.RAM {
			m.RAM, m.Available = n, min(m.Available, n)
		}
	}
	c, _ := os.ReadFile("/proc/cpuinfo")
	for l := range strings.Lines(string(c)) {
		if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "model name" {
			m.Chip = strings.TrimSpace(v)
			break
		}
	}
	m.VRAM = nvidia()
}

func nvidia() int64 {
	b, err := exec.Command("nvidia-smi", "--query-gpu=memory.total", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return 0
	}
	var t int64
	for l := range strings.Lines(string(b)) {
		n, _ := strconv.ParseInt(strings.TrimSpace(l), 10, 64)
		t += n << 20
	}
	return t
}

func free(dir string) int64 {
	var s syscall.Statfs_t
	if syscall.Statfs(dir, &s) != nil {
		return 0
	}
	return int64(s.Bavail) * int64(s.Bsize)
}

func openDirect(path string, n int) (*os.File, []byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECT, 0)
	if err != nil { // certains systèmes de fichiers refusent la lecture directe
		f, err = os.Open(path)
	}
	return f, aligned(n), err
}
