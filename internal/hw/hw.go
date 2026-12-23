// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

// Package hw décrit la machine : mémoire, puce, disque.
package hw

import (
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

type Machine struct {
	OS        string  `json:"os"`
	Arch      string  `json:"arch"`
	Chip      string  `json:"chip"`
	CPUs      int     `json:"cpus"`
	RAM       int64   `json:"ram"`
	Available int64   `json:"available"`
	VRAM      int64   `json:"vram"`    // carte graphique séparée ; 0 sur Apple Silicon
	Unified   bool    `json:"unified"` // mémoire partagée entre processeur et carte graphique
	DiskFree  int64   `json:"disk_free"`
	Bits      int     `json:"bits"`       // 32 ou 64, ceux du programme
	DiskSpeed float64 `json:"disk_speed"` // octets par seconde ; 0 : pas encore mesurée
}

func Detect(dir string) Machine {
	m := Machine{OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runtime.NumCPU()}
	m.Unified = m.OS == "darwin" && m.Arch == "arm64"
	detect(&m)
	m.Bits = strconv.IntSize
	m.DiskFree = Free(dir)
	return m
}

// Free donne la place libre du disque qui porte dir, ou de son plus proche parent.
func Free(dir string) int64 {
	for {
		if _, err := os.Stat(dir); err == nil {
			return free(dir)
		}
		p := filepath.Dir(dir)
		if p == dir {
			return 0
		}
		dir = p
	}
}

var (
	heldMu sync.Mutex
	heldAt time.Time
	heldIs int64
)

// Held est la place que le système retient encore, et dit pouvoir rendre. La
// question est lente : la réponse sert vingt secondes.
func Held(dir string) int64 {
	heldMu.Lock()
	defer heldMu.Unlock()
	if time.Since(heldAt) > 20*time.Second {
		heldIs, heldAt = held(dir), time.Now()
	}
	return heldIs
}

// Release lui demande de la rendre.
func Release(ctx context.Context, n int64) error {
	err := release(ctx, n)
	heldMu.Lock()
	heldAt = time.Time{}
	heldMu.Unlock()
	return err
}

const (
	benchBlock   = 2 << 20
	benchThreads = 8
)

// DiskSpeed mesure la lecture comme le fera le moteur : huit lecteurs, blocs de
// 2 Mo pris au hasard, sans la mémoire tampon du système. Elle lit un modèle déjà
// là, ou à défaut un petit fichier créé puis supprimé.
func DiskSpeed(ctx context.Context, path, dir string) (float64, error) {
	if st, err := os.Stat(path); path == "" || err != nil || st.Size() < 256<<20 {
		f, err := os.CreateTemp(dir, "mesure-*.tmp")
		if err != nil {
			return 0, err
		}
		path = f.Name()
		defer os.Remove(path)
		b := make([]byte, 4<<20)
		for i := range b { // un contenu répétitif serait compressé par certains disques
			b[i] = byte(rand.Uint32())
		}
		for range 128 {
			if _, err := f.Write(b); err != nil {
				f.Close()
				return 0, err
			}
		}
		if err := errors.Join(f.Sync(), f.Close()); err != nil {
			return 0, err
		}
	}
	st, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var n atomic.Int64
	var wg sync.WaitGroup
	var first error
	var once sync.Once
	start := time.Now()
	for range benchThreads {
		wg.Go(func() {
			f, buf, err := openDirect(path, benchBlock)
			if err != nil {
				once.Do(func() { first = err })
				return
			}
			defer f.Close()
			for ctx.Err() == nil {
				at := rand.Int64N(st.Size()/benchBlock) * benchBlock
				k, err := f.ReadAt(buf, at)
				if err != nil {
					once.Do(func() { first = err })
					return
				}
				n.Add(int64(k))
			}
		})
	}
	wg.Wait()
	if n.Load() == 0 {
		return 0, first
	}
	return float64(n.Load()) / time.Since(start).Seconds(), nil
}

// aligned rend un tampon calé sur une page, exigé par la lecture directe.
func aligned(n int) []byte {
	b := make([]byte, n+4096)
	off := (4096 - int(addr(b)&4095)) & 4095
	return b[off : off+n]
}
