// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Les noms publiés par stable-diffusion.cpp, et une archive installée puis refusée
// si son empreinte ne correspond pas.
func TestInstallerStudio(t *testing.T) {
	names := []string{"cudart-sd-bin-win-cu12-x64.zip", "sd-master-c48ce01-bin-Darwin-macOS-26.7.3-arm64.zip", "sd-master-c48ce01-bin-Linux-Ubuntu-24.04-x86_64-rocm-10.1.0.zip",
		"sd-master-c48ce01-bin-Linux-Ubuntu-24.04-x86_64-vulkan.zip", "sd-master-c48ce01-bin-Linux-Ubuntu-24.04-x86_64.zip", "sd-master-c48ce01-bin-win-cpu-x64.zip", "sd-master-c48ce01-bin-win-vulkan-x64.zip"}
	if studioSuffix() == "aucun" || strconv.IntSize == 32 {
		t.Skip("aucun moteur publié pour cette machine")
	}
	i := NewStudioInstaller(t.TempDir())
	var b bytes.Buffer
	if real := os.Getenv("COLOSSE_TEST_STUDIO_ZIP"); real != "" {
		x, err := os.ReadFile(real)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(x)
	} else {
		z := zip.NewWriter(&b)
		w, _ := z.Create(i.exe)
		_, _ = w.Write([]byte("moteur"))
		_ = z.Close()
	}
	h := sha256.Sum256(b.Bytes())
	sum := hex.EncodeToString(h[:])
	asked := ""
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n, ok := strings.CutPrefix(r.URL.Path, "/f/"); ok {
			asked = n
			_, _ = w.Write(b.Bytes())
			return
		}
		l := []map[string]any{}
		for _, n := range names {
			l = append(l, map[string]any{"name": n, "browser_download_url": "http://" + r.Host + "/f/" + n, "digest": "sha256:" + sum, "size": b.Len()})
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{"tag_name": "master-1248-c48ce01", "assets": l}})
	}))
	defer web.Close()
	i.API = web.URL
	if err := i.Install(context.Background(), func(string) {}); err != nil {
		t.Fatal(err)
	}
	p, n := i.Path()
	st, err := os.Stat(p)
	if n != 1248 || err != nil || st.Mode()&0o100 == 0 && !strings.HasSuffix(p, ".exe") {
		t.Fatal(p, n, err)
	}
	if !regexp.MustCompile(`Darwin-macOS|Linux-Ubuntu-24.04-x86_64(-vulkan)?\.zip|win-(cpu|vulkan)`).MatchString(asked) {
		t.Error(asked)
	}
	for _, d := range []string{"master-900-aaaaaaa", "master-1100-bbbbbbb", "a-moi"} {
		_ = os.MkdirAll(filepath.Join(i.Dir, d), 0o755)
		_ = os.WriteFile(filepath.Join(i.Dir, d, "x"), make([]byte, 100), 0o644)
	}
	if n := i.Old(); n != 200 {
		t.Error("anciennes versions", n)
	}
	_ = i.Clean(filepath.Join(i.Dir, "master-900-aaaaaaa", "sd-server")) // encore en marche
	if n := i.Old(); n != 100 {
		t.Error("après nettoyage", n)
	}
	if _, err := os.Stat(filepath.Join(i.Dir, "a-moi")); err != nil {
		t.Error("dossier inconnu effacé")
	}
	if q, _ := i.Path(); q != p {
		t.Error("moteur actuel perdu")
	}
	sum = strings.Repeat("0", 64)
	if err := i.Install(context.Background(), func(string) {}); err == nil {
		t.Error("empreinte fausse acceptée")
	}
}
