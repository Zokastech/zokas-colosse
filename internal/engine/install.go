// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

// Package engine installe et pilote les moteurs de calcul, non modifiés : les
// programmes officiels llama-server (llama.cpp) et sd-server
// (stable-diffusion.cpp), tous deux sous licence MIT.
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

	"github.com/zokastech/zokas-colosse/internal/hub"
)

// MinBuild est la première version qui règle seule la lecture des experts sur le
// disque (--moe-cache-fit).
const MinBuild = 13435

// MinStudio : avant elle, sur Mac, une partie des calculs repassait par le processeur.
const MinStudio = 1248

type Installer struct {
	Dir  string
	API  string // https://api.github.com/repos/…/releases
	HTTP *http.Client

	name string // du projet
	exe  string
	env  string // variable qui indique un moteur fourni par la personne
	tag  *regexp.Regexp
	min  int
	file func(tag string) *regexp.Regexp // l'archive de cette machine
}

func newInstaller(dir, repo, exe, env, tag string, min int, file func(string) *regexp.Regexp) *Installer {
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	_, name, _ := strings.Cut(repo, "/")
	return &Installer{Dir: dir, API: "https://api.github.com/repos/" + repo + "/releases", HTTP: &http.Client{Timeout: 20 * time.Minute},
		name: name, exe: exe, env: env, tag: regexp.MustCompile(tag), min: min, file: file}
}

// NewInstaller s'occupe du moteur de texte.
func NewInstaller(dir string) *Installer {
	return newInstaller(dir, "ggml-org/llama.cpp", "llama-server", "COLOSSE_ENGINE", `^b(\d+)$`, MinBuild, func(tag string) *regexp.Regexp {
		return regexp.MustCompile("^" + regexp.QuoteMeta("llama-"+tag+suffix()) + "$")
	})
}

// NewStudioInstaller s'occupe du moteur d'images et de vidéos.
func NewStudioInstaller(dir string) *Installer {
	return newInstaller(dir, "leejet/stable-diffusion.cpp", "sd-server", "COLOSSE_STUDIO", `^master-(\d+)-[0-9a-f]{7,}$`, MinStudio, func(tag string) *regexp.Regexp {
		return regexp.MustCompile("^sd-master-" + tag[strings.LastIndex(tag, "-")+1:] + "-bin-" + studioSuffix() + `\.zip$`)
	})
}

// Path rend le moteur à utiliser : celui de COLOSSE_ENGINE, sinon le plus récent
// installé ici. Vide : aucun.
func (i *Installer) Path() (string, int) {
	if p := os.Getenv(i.env); p != "" {
		return p, 0
	}
	es, _ := os.ReadDir(i.Dir)
	best, at := "", 0
	for _, e := range es {
		m := i.tag.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		if n <= at {
			continue
		}
		_ = filepath.WalkDir(filepath.Join(i.Dir, e.Name()), func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && d.Name() == i.exe {
				best, at = p, n
				return filepath.SkipAll
			}
			return nil
		})
	}
	if best == "" {
		return i.beside(), 0
	}
	return best, at
}

// beside cherche un moteur livré avec COLOSSE, dans le dossier « moteur » voisin du
// programme. C'est le cas de la version Windows 32 bits.
func (i *Installer) beside() string {
	me, err := os.Executable()
	if err != nil {
		return ""
	}
	p := filepath.Join(filepath.Dir(me), "moteur", i.exe)
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

// old liste les versions remplacées, et les restes d'installations interrompues.
func (i *Installer) old() (out []string) {
	_, best := i.Path()
	if best == 0 {
		return nil // aucune version sûre à garder, ou moteur fourni par la personne
	}
	es, _ := os.ReadDir(i.Dir)
	for _, e := range es {
		m := i.tag.FindStringSubmatch(e.Name())
		if m != nil {
			if n, _ := strconv.Atoi(m[1]); n < best {
				out = append(out, filepath.Join(i.Dir, e.Name()))
			}
		} else if st, err := e.Info(); err == nil && strings.HasPrefix(e.Name(), "nouveau-") && time.Since(st.ModTime()) > time.Hour {
			out = append(out, filepath.Join(i.Dir, e.Name()))
		}
	}
	return out
}

// Old est la place prise par ces versions.
func (i *Installer) Old() (n int64) {
	for _, d := range i.old() {
		_ = filepath.WalkDir(d, func(_ string, e os.DirEntry, err error) error {
			if err == nil && e.Type().IsRegular() {
				if st, err := e.Info(); err == nil {
					n += st.Size()
				}
			}
			return nil
		})
	}
	return n
}

// Clean les efface, sauf celle qui contient le programme keep, encore en marche.
func (i *Installer) Clean(keep string) error {
	var errs []error
	for _, d := range i.old() {
		if !strings.HasPrefix(keep, d+string(filepath.Separator)) {
			errs = append(errs, os.RemoveAll(d))
		}
	}
	return errors.Join(errs...)
}

func suffix() string {
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	switch runtime.GOOS {
	case "darwin":
		return "-bin-macos-" + arch + ".tar.gz"
	case "windows":
		if vulkan() {
			return "-bin-win-vulkan-" + arch + ".zip"
		}
		return "-bin-win-cpu-" + arch + ".zip"
	}
	if vulkan() {
		return "-bin-ubuntu-vulkan-" + arch + ".tar.gz"
	}
	return "-bin-ubuntu-" + arch + ".tar.gz"
}

// vulkan dit si une carte graphique est utilisable, quelle que soit sa marque.
func vulkan() bool {
	if runtime.GOOS == "windows" {
		_, err := os.Stat(filepath.Join(os.Getenv("SystemRoot"), "System32", "vulkan-1.dll"))
		return err == nil
	}
	_, err := exec.LookPath("vulkaninfo")
	return err == nil
}

// studioSuffix : le nom porte la version du système qui a servi à construire.
func studioSuffix() string {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "darwin/arm64", "darwin/amd64": // le paquet contient les deux puces
		return `Darwin-macOS-[\d.]+-arm64`
	case "windows/amd64":
		if vulkan() {
			return "win-vulkan-x64"
		}
		return "win-cpu-x64"
	case "linux/amd64":
		if vulkan() {
			return `Linux-Ubuntu-[\d.]+-x86_64-vulkan`
		}
		return `Linux-Ubuntu-[\d.]+-x86_64`
	}
	return "aucun"
}

// Install télécharge la dernière version publiée par le projet. L'empreinte donnée
// par GitHub est exigée : sans elle, ou si elle diffère, rien n'est installé.
func (i *Installer) Install(ctx context.Context, say func(string)) error {
	if strconv.IntSize == 32 {
		return fmt.Errorf("%s n'est pas publié pour les systèmes 32 bits. Pour le texte, gardez le dossier « moteur » livré avec COLOSSE à côté du programme. Les images et les vidéos demandent un système 64 bits.", i.name)
	}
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
		return fmt.Errorf("GitHub répond %d. Réessayez dans une heure, ou indiquez votre propre moteur avec %s.", res.StatusCode, i.env)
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
		m := i.tag.FindStringSubmatch(v.Tag)
		if m == nil {
			continue
		}
		if n, _ := strconv.Atoi(m[1]); n < i.min {
			continue
		}
		mine := i.file(v.Tag)
		for _, a := range v.Assets {
			if !mine.MatchString(a.Name) {
				continue
			}
			want, ok := strings.CutPrefix(a.Digest, "sha256:")
			if !ok || a.Size > 1<<30 {
				continue
			}
			say("Téléchargement du moteur " + i.name + " " + v.Tag)
			return i.fetch(ctx, v.Tag, a.Name, a.URL, want, a.Size)
		}
	}
	return fmt.Errorf("Aucune version récente de %s n'est publiée pour cette machine. Compilez-la et indiquez-la avec %s.", i.name, i.env)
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
	return hub.Rename(tmp, dst)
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
