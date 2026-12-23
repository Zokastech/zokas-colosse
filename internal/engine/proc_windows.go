// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func group(c *exec.Cmd)     { c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
func interrupt(c *exec.Cmd) { _ = c.Process.Kill() }
func kill(c *exec.Cmd)      { _ = c.Process.Kill() }

func isEngine(pid int) bool {
	b, err := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/NH").Output()
	return err == nil && (strings.Contains(string(b), "llama-server") || strings.Contains(string(b), "sd-server"))
}
