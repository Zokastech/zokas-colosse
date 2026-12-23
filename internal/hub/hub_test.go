// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package hub

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type file struct {
	path string
	size int64
}

// TestDepotsReels reprend les vraies listes de fichiers de Hugging Face, relevées
// le 23 décembre 2026 : les fichiers d'appoint ne doivent jamais être proposés.
func TestDepotsReels(t *testing.T) {
	for _, c := range []struct {
		repo, want string
		files      []file
	}{
		{"ggml-org/Qwen3.8-Flash-Next-GGUF", "Q2_K IQ4_NL Q8_0", []file{
			{"Qwen3.8-Flash-Next-IQ4_NL-00001-of-00002.gguf", 10900000},
			{"Qwen3.8-Flash-Next-IQ4_NL-00002-of-00002.gguf", 102000000000},
			{"Qwen3.8-Flash-Next-Q2_K-00001-of-00002.gguf", 10900000},
			{"Qwen3.8-Flash-Next-Q2_K-00002-of-00002.gguf", 83100000000},
			{"Qwen3.8-Flash-Next-Q8_0-00001-of-00002.gguf", 10900000},
			{"Qwen3.8-Flash-Next-Q8_0-00002-of-00002.gguf", 163000000000},
			{"dflash-Qwen3.8-Flash-Next-Q4_0.gguf", 350635552},
			{"dflash-Qwen3.8-Flash-Next-Q8_0.gguf", 652000000},
			{"mmproj-Qwen3.8-Flash-Next-Q8_0.gguf", 617000000},
			{"mtp-Qwen3.8-Flash-Next-BF16.gguf", 7770000000},
			{"mtp-Qwen3.8-Flash-Next-Q4_0.gguf", 2200000000},
		}},
		{"ggml-org/gpt-oss-120b-GGUF", "MXFP4", []file{
			{"eagle3-gpt-oss-120b-Q8_0.gguf", 800000000},
			{"eagle3-gpt-oss-120b-BF16.gguf", 1600000000},
			{"gpt-oss-120b-MXFP4.gguf", 63400000000},
		}},
		{"ggml-org/Qwen3.6-35B-A3B-GGUF", "Q4_K_M Q8_0 BF16", []file{
			{"dflash-Qwen3.6-35B-A3B-Q8_0.gguf", 400000000},
			{"nouveau-Qwen3.6-35B-A3B-Q4_0.gguf", 900000000},
			{"Qwen3.6-35B-A3B-Q4_K_M.gguf", 20500000000},
			{"Qwen3.6-35B-A3B-Q8_0.gguf", 36900000000},
			{"Qwen3.6-35B-A3B-BF16.gguf", 69400000000},
		}},
		{"unsloth/Qwen3-Next-80B-A3B-Instruct-GGUF", "UD-TQ1_0 BF16", []file{
			{"Qwen3-Next-80B-A3B-Instruct-UD-TQ1_0.gguf", 20500000000},
			{"BF16/Qwen3-Next-80B-A3B-Instruct-BF16-00001-of-00001.gguf", 159500000000},
		}},
		{"bartowski/Qwen_Qwen3-8B-GGUF", "Q4_K_M", []file{
			{"Qwen_Qwen3-8B-Q4_K_M.gguf", 5000000000},
		}},
		{"autre/Qwen3-8B-GGUF", "Q4_K_M", []file{
			{"Qwen_Qwen3-8B-Q4_K_M.gguf", 5000000000},
		}},
	} {
		h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.Contains(r.URL.Path, "/tree/") {
				_ = json.NewEncoder(w).Encode(map[string]any{"sha": strings.Repeat("a", 40)})
				return
			}
			var l []any
			for _, f := range c.files {
				l = append(l, map[string]any{"path": f.path, "size": f.size, "lfs": map[string]any{"oid": strings.Repeat("b", 64)}})
			}
			_ = json.NewEncoder(w).Encode(l)
		}))
		cl := &Client{Base: h.URL, HTTP: h.Client()}
		vs, err := cl.Variants(t.Context(), c.repo)
		eye, e := cl.Vision(t.Context(), c.repo)
		h.Close()
		if e != nil || (eye != nil) != strings.Contains(c.repo, "Qwen3.8") || eye != nil && eye.Files[0].Path != "mmproj-Qwen3.8-Flash-Next-Q8_0.gguf" {
			t.Errorf("%s : complément d'images %+v %v", c.repo, eye, e)
		}
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, v := range vs {
			got = append(got, v.Quant)
			if strings.Contains(v.Files[0].Path, "dflash") || strings.Contains(v.Files[0].Path, "eagle") {
				t.Errorf("fichier d'appoint proposé : %s", v.Files[0].Path)
			}
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s : %q, attendu %q", c.repo, g, c.want)
		}
	}
}
