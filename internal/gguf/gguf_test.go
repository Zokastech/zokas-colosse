// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package gguf

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func FuzzParse(f *testing.F) {
	var b bytes.Buffer
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	s := func(x string) { w(uint64(len(x))); b.WriteString(x) }
	b.WriteString("GGUF")
	w(uint32(3))
	w(uint64(2))
	w(uint64(2))
	s("general.architecture")
	w(uint32(8))
	s("zz")
	s("zz.expert_count")
	w(uint32(4))
	w(uint32(4))
	for i, n := range []string{"blk.0.ffn_up_exps.weight", "output.weight"} {
		s(n)
		w(uint32(1))
		w(uint64(16))
		w(uint32(0))
		w(uint64(i * 64))
	}
	size := int64((b.Len()+31)/32*32 + 128)
	x, err := Parse(bytes.NewReader(b.Bytes()), size)
	if err != nil {
		f.Fatal(err)
	}
	if in := Summarize([]*File{x}, size); in.Expert != 64 || in.Fixed != 64 || in.Experts != 4 {
		f.Fatalf("%+v", in)
	}
	f.Add(b.Bytes())
	f.Fuzz(func(t *testing.T, d []byte) {
		if x, err := Parse(bytes.NewReader(d), int64(len(d))); err == nil {
			Summarize([]*File{x}, int64(len(d)))
		}
	})
}
