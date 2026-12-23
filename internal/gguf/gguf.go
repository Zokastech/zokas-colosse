// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

// Package gguf lit l'en-tête d'un modèle GGUF, sur le disque ou à distance, sans
// charger ses poids. Il dit surtout quelle part du modèle doit rester en mémoire
// et quelle part peut être lue sur le disque à la demande.
package gguf

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
)

type Tensor struct {
	Name  string
	Bytes int64
	off   uint64
}

type File struct {
	KV      map[string]any // tableaux longs : seule leur longueur est gardée ([]any nil)
	Tensors []Tensor
}

// Info résume un modèle, tous ses morceaux réunis.
type Info struct {
	Arch       string `json:"arch"`
	Name       string `json:"name"`
	Layers     int    `json:"layers"`
	Context    int    `json:"context"`
	Experts    int    `json:"experts"`      // par couche ; 0 : modèle dense
	ExpertsUse int    `json:"experts_used"` // réellement calculés pour un mot
	Total      int64  `json:"total"`
	Expert     int64  `json:"expert_bytes"` // lus à la demande
	Lazy       int64  `json:"lazy_bytes"`   // tables consultées ligne à ligne sur le disque
	Fixed      int64  `json:"fixed_bytes"`  // toujours en mémoire
	KVPerToken int64  `json:"kv_per_token"` // majorant, par jeton de contexte
	Tools      bool   `json:"tools"`
}

const (
	maxKV      = 1 << 16
	maxTensors = 1 << 20
	maxString  = 16 << 20
	maxArray   = 1 << 26
)

type reader struct {
	r   *bufio.Reader
	n   int64
	err error
}

func (r *reader) read(b []byte) {
	if r.err != nil {
		return
	}
	n, err := io.ReadFull(r.r, b)
	r.n += int64(n)
	r.err = err
}
func (r *reader) skip(n int64) {
	if r.err != nil {
		return
	}
	m, err := io.CopyN(io.Discard, r.r, n)
	r.n += m
	r.err = err
}
func (r *reader) u32() uint32 { var b [4]byte; r.read(b[:]); return binary.LittleEndian.Uint32(b[:]) }
func (r *reader) u64() uint64 { var b [8]byte; r.read(b[:]); return binary.LittleEndian.Uint64(b[:]) }
func (r *reader) str() string {
	n := r.u64()
	if r.err == nil && n > maxString {
		r.err = errors.New("texte trop long")
	}
	if r.err != nil {
		return ""
	}
	var b strings.Builder // grandit avec ce qui arrive vraiment, pas avec la longueur annoncée
	m, err := io.CopyN(&b, r.r, int64(n))
	r.n += m
	r.err = err
	return b.String()
}

var width = map[uint32]int64{0: 1, 1: 1, 2: 2, 3: 2, 4: 4, 5: 4, 6: 4, 7: 1, 10: 8, 11: 8, 12: 8}

func (r *reader) value(t uint32) any {
	var b [8]byte
	switch t {
	case 8:
		return r.str()
	case 9:
		et, n := r.u32(), r.u64()
		if r.err == nil && (n > maxArray || et == 9) {
			r.err = errors.New("tableau refusé")
		}
		if r.err != nil {
			return nil
		}
		if n <= 1024 && et != 8 {
			out := make([]any, 0, n)
			for range n {
				out = append(out, r.value(et))
			}
			return out
		}
		if et == 8 {
			for i := uint64(0); i < n && r.err == nil; i++ {
				l := r.u64()
				if l > maxString {
					r.err = errors.New("texte trop long")
					break
				}
				r.skip(int64(l))
			}
			return []any(nil)
		}
		w, ok := width[et]
		if !ok {
			r.err = fmt.Errorf("type %d inconnu", et)
			return nil
		}
		r.skip(int64(n) * w)
		return []any(nil)
	}
	w, ok := width[t]
	if !ok {
		if r.err == nil {
			r.err = fmt.Errorf("type %d inconnu", t)
		}
		return nil
	}
	r.read(b[:w])
	u := binary.LittleEndian.Uint64(b[:])
	switch t {
	case 1:
		return int64(int8(u))
	case 3:
		return int64(int16(u))
	case 5:
		return int64(int32(u))
	case 6:
		return float64(math.Float32frombits(uint32(u)))
	case 7:
		return u != 0
	case 12:
		return math.Float64frombits(u)
	}
	return int64(u)
}

// Parse lit un en-tête. size est la taille du fichier entier : la taille d'un
// tenseur est l'écart avec le suivant, ce qui évite de connaître chaque format
// de compression, y compris ceux à venir.
func Parse(src io.Reader, size int64) (*File, error) {
	r := &reader{r: bufio.NewReaderSize(src, 1<<20)}
	if m := r.u32(); r.err == nil && m != 0x46554747 {
		return nil, errors.New("ce fichier n'est pas un modèle GGUF")
	}
	if v := r.u32(); r.err == nil && (v < 2 || v > 3) {
		return nil, fmt.Errorf("version GGUF %d non prise en charge", v)
	}
	nt, nk := r.u64(), r.u64()
	if r.err == nil && (nt > maxTensors || nk > maxKV) {
		return nil, errors.New("en-tête GGUF invalide")
	}
	f := &File{KV: map[string]any{}}
	for i := uint64(0); i < nk && r.err == nil; i++ {
		k := r.str()
		f.KV[k] = r.value(r.u32())
	}
	for i := uint64(0); i < nt && r.err == nil; i++ {
		t := Tensor{Name: r.str()}
		d := r.u32()
		if r.err == nil && d > 8 {
			r.err = errors.New("tenseur invalide")
		}
		for range d {
			r.u64()
		}
		r.u32()
		t.off = r.u64()
		f.Tensors = append(f.Tensors, t)
	}
	if r.err != nil {
		return nil, fmt.Errorf("en-tête GGUF illisible : %w", r.err)
	}
	align := int64(32)
	if a, ok := f.KV["general.alignment"].(int64); ok && a > 0 && a <= 1<<20 {
		align = a
	}
	data := (r.n + align - 1) / align * align
	sort.Slice(f.Tensors, func(i, j int) bool { return f.Tensors[i].off < f.Tensors[j].off })
	for i := range f.Tensors {
		end := size - data
		if i+1 < len(f.Tensors) {
			end = int64(f.Tensors[i+1].off)
		}
		if f.Tensors[i].Bytes = end - int64(f.Tensors[i].off); f.Tensors[i].Bytes < 0 {
			return nil, errors.New("modèle GGUF incomplet ou abîmé")
		}
	}
	return f, nil
}

func (f *File) num(k string) int64 {
	switch v := f.KV[k].(type) {
	case int64:
		return v
	case []any: // une valeur par couche : la plus grande majore le besoin
		var m int64
		for _, x := range v {
			if n, ok := x.(int64); ok {
				m = max(m, n)
			}
		}
		return m
	}
	return 0
}

// Helper dit que le fichier accompagne un modèle au lieu d'en être un.
func (in Info) Helper() bool {
	for _, a := range []string{"dflash", "eagle", "dspark", "mtp", "clip", "mmproj", "bert", "t5encoder", "wavtokenizer", "embedding", "assistant"} {
		if strings.Contains(in.Arch, a) {
			return true
		}
	}
	return false
}

// Summarize réunit les morceaux d'un modèle.
func Summarize(files []*File, total int64) Info {
	in := Info{Total: total}
	for _, f := range files {
		if a, _ := f.KV["general.architecture"].(string); a != "" && in.Arch == "" {
			in.Arch = a
			in.Name, _ = f.KV["general.name"].(string)
			g := func(k string) int64 { return f.num(a + "." + k) }
			in.Layers, in.Context = int(g("block_count")), int(g("context_length"))
			in.Experts, in.ExpertsUse = int(g("expert_count")), int(g("expert_used_count"))
			heads, kv := g("attention.head_count"), g("attention.head_count_kv")
			if kv == 0 {
				kv = heads
			}
			k, v := g("attention.key_length"), g("attention.value_length")
			if k == 0 && heads > 0 {
				k = g("embedding_length") / heads
			}
			if v == 0 {
				v = k
			}
			in.KVPerToken = int64(in.Layers) * kv * (k + v) * 2 // demi-précision
			tpl, _ := f.KV["tokenizer.chat_template"].(string)
			in.Tools = strings.Contains(tpl, "tools")
		}
		for _, t := range f.Tensors {
			switch {
			case strings.Contains(t.Name, "_exps"):
				in.Expert += t.Bytes
			case strings.HasPrefix(t.Name, "per_layer_token_embd") && t.Bytes > 4<<30:
				in.Lazy += t.Bytes
			default:
				in.Fixed += t.Bytes
			}
		}
	}
	if in.Experts == 0 {
		in.Fixed += in.Expert
		in.Expert = 0
	}
	return in
}
