// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"testing"

	"github.com/zokastech/zokas-colosse/internal/gguf"
	"github.com/zokastech/zokas-colosse/internal/hw"
)

const g = 1 << 30

func mac(ram, free int64) hw.Machine {
	return hw.Machine{RAM: ram * g, Unified: true, DiskFree: free * g, DiskSpeed: 5e9}
}

func TestPlan(t *testing.T) {
	moe := gguf.Info{Total: 46 * g, Expert: 43 * g, Fixed: 3 * g, Experts: 512, ExpertsUse: 10, Layers: 48, Context: 262144, KVPerToken: 50 << 10}
	dense := gguf.Info{Total: 40 * g, Fixed: 40 * g, Layers: 80, Context: 131072, KVPerToken: 160 << 10}
	for _, c := range []struct {
		name string
		in   gguf.Info
		m    hw.Machine
		mode Mode
		disk bool
		min  float64
	}{
		{"80B sur 16 Go", moe, mac(16, 200), Stream, true, 6},
		{"80B sur 64 Go", moe, mac(64, 200), Stream, true, 20},
		{"80B sur 96 Go", moe, mac(96, 200), Memory, true, 0},
		{"80B sur 8 Go", moe, mac(8, 200), Stream, true, 5},
		{"80B, disque plein", moe, mac(16, 50), Stream, false, 6},
		{"70B dense sur 16 Go", dense, mac(16, 200), Slow, true, 0.1},
		{"70B dense sur 64 Go", dense, mac(64, 200), Memory, true, 0},
		{"partie fixe trop lourde", gguf.Info{Total: 90 * g, Expert: 60 * g, Fixed: 30 * g, Experts: 8, ExpertsUse: 2}, mac(32, 200), Never, true, 0},
	} {
		p := Make(c.in, c.m, 0, 0)
		if p.Mode != c.mode || p.DiskOK != c.disk || p.MinSpeed < c.min {
			t.Errorf("%s : %+v", c.name, p)
		}
		if p.Mode != Never && p.Fixed+p.Cache > max(p.Budget, p.Fixed) {
			t.Errorf("%s : dépasse le budget : %+v", c.name, p)
		}
	}
	if p := Make(moe, mac(16, 0), moe.Total, 0); !p.DiskOK {
		t.Error("un modèle déjà là ne demande plus de place")
	}
}

// TestPetitPC : un vrai PC, Windows 10 en 32 bits, 2,41 Go utilisables.
func TestPetitPC(t *testing.T) {
	pc := hw.Machine{RAM: 2588000000, Bits: 32, DiskFree: 50 * g, DiskSpeed: 8e7}
	small := gguf.Info{Total: 532517120, Fixed: 532517120, Layers: 24, Context: 262144, KVPerToken: 12 << 10}
	if p := Make(small, pc, 0, 0); p.Mode != Memory || p.Context < 4096 {
		t.Errorf("%+v", p)
	}
	big := small
	big.Total, big.Fixed = 1280835840, 1280835840
	if p := Make(big, pc, 0, 0); p.Mode == Memory {
		t.Errorf("%+v", p)
	}
	if b := Budget(hw.Machine{RAM: 8 * g, Bits: 32}); b > 3*g/2 {
		t.Error(b)
	}
}

// TestMacReel : fichier et machine d'une vraie panne (Mac M5, 16 Go).
func TestMacReel(t *testing.T) {
	m := hw.Machine{RAM: 17179869184, Unified: true, DiskFree: 67897913344, DiskSpeed: 6.39e9}
	if p := Make(gguf.Info{Arch: "dflash", Layers: 5, Context: 262144, Total: 350635552, Fixed: 339686400, KVPerToken: 20480}, m, 350635552, 0); p.Mode != Never || !p.Helper {
		t.Fatalf("%+v", p)
	}
	q := gguf.Info{Arch: "qwen4exp", Layers: 40, Context: 1048576, Experts: 256, ExpertsUse: 8, Total: 32897838496, Expert: 18119393280, Lazy: 11520258048, Fixed: 3247182336, KVPerToken: 81920}
	if p := Make(q, m, 0, 0); p.Mode != Stream || !p.DiskOK || p.MinSpeed < 10 {
		t.Fatalf("%+v", p)
	}
}
