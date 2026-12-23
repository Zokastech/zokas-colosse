// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package engine

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func group(c *exec.Cmd)     { c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func interrupt(c *exec.Cmd) { _ = syscall.Kill(-c.Process.Pid, syscall.SIGTERM) }
func kill(c *exec.Cmd)      { _ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }

func isEngine(pid int) bool {
	b, err := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	return err == nil && (strings.Contains(string(b), "llama-server") || strings.Contains(string(b), "sd-server"))
}
