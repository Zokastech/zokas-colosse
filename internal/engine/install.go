// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

// Package engine installe et pilote le moteur de calcul : le programme officiel
// llama-server du projet llama.cpp (licence MIT), non modifié.
package engine

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// MinBuild est la première version qui règle seule la lecture des experts sur le
// disque (--moe-cache-fit).
const MinBuild = 13435

type Installer struct {
	Dir  string
	API  string // https://api.github.com/repos/ggml-org/llama.cpp/releases
	HTTP *http.Client
}

func NewInstaller(dir string) *Installer {
	return &Installer{Dir: dir, API: "https://api.github.com/repos/ggml-org/llama.cpp/releases", HTTP: &http.Client{Timeout: 20 * time.Minute}}
}

func exe() string {
	if runtime.GOOS == "windows" {
		return "llama-server.exe"
	}
	return "llama-server"
}

// Path rend le moteur à utiliser : celui de COLOSSE_ENGINE, sinon le plus récent
// installé ici. Vide : aucun.
func (i *Installer) Path() (string, int) {
	if p := os.Getenv("COLOSSE_ENGINE"); p != "" {
		return p, 0
	}
	es, _ := os.ReadDir(i.Dir)
	best, at := "", 0
	for _, e := range es {
		n, err := strconv.Atoi(strings.TrimPrefix(e.Name(), "b"))
		if err != nil || n <= at {
			continue
		}
		_ = filepath.WalkDir(filepath.Join(i.Dir, e.Name()), func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && d.Name() == exe() {
				best, at = p, n
				return filepath.SkipAll
			}
			return nil
		})
	}
	return best, at
}

func suffix() string {
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	switch runtime.GOOS {
	case "darwin":
		return "-bin-macos-" + arch + ".tar.gz"
	case "windows":
		if _, err := os.Stat(filepath.Join(os.Getenv("SystemRoot"), "System32", "vulkan-1.dll")); err == nil {
			return "-bin-win-vulkan-" + arch + ".zip"
		}
		return "-bin-win-cpu-" + arch + ".zip"
	}
	if _, err := exec.LookPath("vulkaninfo"); err == nil {
		return "-bin-ubuntu-vulkan-" + arch + ".tar.gz"
	}
	return "-bin-ubuntu-" + arch + ".tar.gz"
}

var reTag = regexp.MustCompile(`^b(\d+)$`)

// Install télécharge la dernière version publiée par llama.cpp. L'empreinte donnée
// par GitHub est exigée : sans elle, ou si elle diffère, rien n'est installé.
func (i *Installer) Install(ctx context.Context, say func(string)) error {
	r, err := http.NewRequestWithContext(ctx, "GET", i.API+"?per_page=15", nil)
	if err != nil {
		return err
	}
	r.Header.Set("Accept", "application/vnd.github+json")
	r.Header.Set("User-Agent", "zokas-colosse")
	res, err := i.HTTP.Do(r)
	if err != nil {
		return fmt.Errorf("GitHub ne répond pas : %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("GitHub répond %d. Réessayez dans une heure, ou indiquez votre propre llama-server avec COLOSSE_ENGINE.", res.StatusCode)
	}
	var rel []struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
			Size   int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(&rel); err != nil {
		return err
	}
	for _, v := range rel {
		m := reTag.FindStringSubmatch(v.Tag)
		if m == nil {
			continue
		}
		if n, _ := strconv.Atoi(m[1]); n < MinBuild {
			continue
		}
		for _, a := range v.Assets {
			if a.Name != "llama-"+v.Tag+suffix() {
				continue
			}
			want, ok := strings.CutPrefix(a.Digest, "sha256:")
			if !ok || a.Size > 1<<30 {
				continue
			}
			say("Téléchargement du moteur llama.cpp " + v.Tag)
			return i.fetch(ctx, v.Tag, a.Name, a.URL, want, a.Size)
		}
	}
	return errors.New("Aucune version récente de llama.cpp n'est publiée pour cette machine. Compilez-la et indiquez-la avec COLOSSE_ENGINE.")
}

func (i *Installer) fetch(ctx context.Context, tag, name, u, want string, size int64) error {
	r, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return err
	}
	res, err := i.HTTP.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("Téléchargement du moteur refusé (%d).", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, size+1))
	if err != nil {
		return err
	}
	if h := sha256.Sum256(b); hex.EncodeToString(h[:]) != want {
		return errors.New("Le moteur téléchargé ne correspond pas à l'empreinte publiée : il n'est pas installé.")
	}
	if err := os.MkdirAll(i.Dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(i.Dir, "nouveau-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if strings.HasSuffix(name, ".zip") {
		err = unzip(b, tmp)
	} else {
		err = untar(b, tmp)
	}
	if err != nil {
		return fmt.Errorf("Archive du moteur illisible : %w", err)
	}
	dst := filepath.Join(i.Dir, tag)
	_ = os.RemoveAll(dst)
	return os.Rename(tmp, dst)
}

const maxFile = 2 << 30

func save(dst string, r io.Reader, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode&0o755|0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(r, maxFile))
	return errors.Join(err, f.Close())
}

func untar(b []byte, dir string) error {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	t := tar.NewReader(z)
	for {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(filepath.FromSlash(h.Name))
		if !filepath.IsLocal(name) {
			return fmt.Errorf("chemin interdit : %s", h.Name)
		}
		dst := filepath.Join(dir, name)
		switch h.Typeflag {
		case tar.TypeReg:
			if err := save(dst, t, os.FileMode(h.Mode)); err != nil {
				return err
			}
		case tar.TypeSymlink: // les bibliothèques ont des alias dans le même dossier
			if h.Linkname != filepath.Base(h.Linkname) || h.Linkname == ".." {
				return fmt.Errorf("lien interdit : %s", h.Linkname)
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := os.Symlink(h.Linkname, dst); err != nil {
				return err
			}
		}
	}
}

func unzip(b []byte, dir string) error {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return err
	}
	for _, f := range z.File {
		name := filepath.FromSlash(f.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("chemin interdit : %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		err = save(filepath.Join(dir, name), r, 0o755)
		r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
