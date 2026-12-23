// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zokastech/zokas-colosse/internal/hw"
)

// studio lance COLOSSE avec un faux moteur et quatre petits modèles.
func studio(t *testing.T, env ...string) (*app, func() []M) {
	if runtime.GOOS == "windows" {
		t.Skip("faux moteur en Python")
	}
	files := map[string][]byte{"o/img/img.gguf": []byte("image"), "o/edit/edit.gguf": []byte("modifie"), "o/vid/vid.gguf": []byte("video"), "o/commun/texte.gguf": []byte("texte")}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		switch {
		case p == "api/models" && r.URL.Query().Get("filter") == "base_model:quantized:q/texte":
			_ = json.NewEncoder(w).Encode([]M{{"id": "x/autre-GGUF", "tags": []string{"gguf"}}, {"id": "q/texte-GGUF", "tags": []string{"gguf", "base_model:quantized:q/texte"}}})
		case p == "api/models/Wan-AI/Wan2.2-Animate-14B":
			_ = json.NewEncoder(w).Encode(M{"sha": commit, "pipeline_tag": "video-to-video"})
		case strings.HasPrefix(p, "api/models/"):
			repo := strings.TrimPrefix(p, "api/models/")
			repo, _, tree := strings.Cut(repo, "/tree/")
			if !tree {
				_ = json.NewEncoder(w).Encode(M{"sha": commit, "pipeline_tag": "text-generation"})
				return
			}
			l := []M{}
			for n, b := range files {
				if f, ok := strings.CutPrefix(n, repo+"/"); ok {
					h := sha256.Sum256(b)
					l = append(l, M{"path": f, "size": len(b), "lfs": M{"oid": hex.EncodeToString(h[:])}})
				}
			}
			_ = json.NewEncoder(w).Encode(l)
		default:
			b := files[strings.Replace(p, "/resolve/"+commit, "", 1)]
			http.ServeContent(w, r, "x", time.Time{}, bytes.NewReader(b))
		}
	}))
	t.Cleanup(web.Close)
	bin, _ := filepath.Abs("../../tools/faux_studio.py")
	t.Setenv("COLOSSE_STUDIO", bin)
	log := filepath.Join(t.TempDir(), "demandes")
	t.Setenv("FAUX_JOURNAL", log)
	for i := 0; i+1 < len(env); i += 2 {
		t.Setenv(env[i], env[i+1])
	}
	a := start(t, t.TempDir(), &face{Server: web})
	set := func(n string) [][]File {
		return [][]File{{{"--diffusion-model", "o/" + n, n + ".gguf", 7}, {"--llm", "o/commun", "texte.gguf", 5}}}
	}
	a.m.mu.Lock()
	a.s.Art.Makers = []Maker{{ID: "img", Kind: "image", Name: "Image", Steps: 3, CFG: 1, Files: set("img")}, {ID: "edit", Kind: "image", Name: "Modifie", From: true, Steps: 2, Files: set("edit")},
		{ID: "vid", Kind: "video", Name: "Vidéo", From: true, Steps: 3, Method: "lcm", Sigmas: []float64{1, 0.5, 0}, FPS: 16, Every: 4, Files: set("vid")},
		{ID: "grand", Kind: "video", Name: "Grand", From: true, Only: true, Steps: 2, High: 1, FPS: 16, Every: 4, Files: [][]File{append(set("vid")[0], File{boost, "o/img", "img.gguf", 5}, File{boostHigh, "o/edit", "edit.gguf", 7})}},
		{ID: "lourd", Kind: "video", Name: "Lourd", Work: 1 << 50, Files: set("vid")}}
	a.m.mu.Unlock()
	return a, func() (out []M) {
		b, _ := os.ReadFile(log)
		for _, l := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
			var v M
			_ = json.Unmarshal(l, &v)
			out = append(out, v)
		}
		return out
	}
}

func (a *app) get(id string) {
	a.t.Helper()
	if c, s := a.call("POST", "/api/create/models/"+id, nil, nil); c != 200 {
		a.t.Fatal(c, s)
	}
	wait(a.t, "modèle "+id, func() bool {
		return slices.ContainsFunc(a.s.Art.View().Makers, func(m MakerView) bool { return m.ID == id && m.Status == "pret" })
	})
}

func (a *app) order(o M) string {
	a.t.Helper()
	var r struct{ IDs []string }
	if c, s := a.call("POST", "/api/create", o, &r); c != 200 || len(r.IDs) == 0 {
		a.t.Fatal(c, s)
	}
	return r.IDs[0]
}

func (a *app) end(id string) Creation {
	a.t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	c, err := a.s.Art.Wait(ctx, id)
	must(a.t, err)
	return c
}

func TestCreer(t *testing.T) {
	a, seen := studio(t)
	if c, _ := a.call("POST", "/api/create", M{"model": "img", "prompt": "x", "w": 256, "h": 256}, nil); c != 409 {
		t.Error("création sans modèle téléchargé", c)
	}
	if c, s := a.call("POST", "/api/create/models/lourd", nil, nil); c != 409 || !strings.Contains(s, "mémoire") {
		t.Error(c, s)
	}
	a.get("img")
	a.get("edit")
	a.get("vid")
	img := a.order(M{"model": "img", "prompt": "un phare secret", "w": 256, "h": 320, "seed": 7})
	if c := a.end(img); c.Status != "pret" || c.Seed != 7 || c.Took <= 0 {
		t.Fatalf("%+v", c)
	}
	code, body := a.call("GET", "/api/create/items/"+img+"/file", nil, nil)
	im, err := png.Decode(strings.NewReader(body)) // la marque ajoutée ne casse pas le fichier
	must(t, err)
	if code != 200 || im.Bounds().Dx() != 256 || !strings.Contains(body, "AI-generated") || strings.Contains(body, "phare") {
		t.Error("fichier", code, im.Bounds())
	}
	// Une image faite ici peut être modifiée, ou animée, à la bonne taille.
	if c := a.end(a.order(M{"model": "edit", "prompt": "la nuit", "from": img, "w": 320, "h": 256})); c.Status != "pret" {
		t.Fatalf("%+v", c)
	}
	vid := a.order(M{"model": "vid", "prompt": "la mer bouge", "from": img, "w": 448, "h": 256, "seconds": 3})
	if c := a.end(vid); c.Status != "pret" {
		t.Fatalf("%+v", c)
	}
	a.get("grand")
	if c, _ := a.call("POST", "/api/create", M{"model": "grand", "prompt": "x", "w": 256, "h": 256}, nil); c != 409 {
		t.Error("ce modèle part toujours d'une image", c)
	}
	if c := a.end(a.order(M{"model": "grand", "prompt": "x", "from": img, "w": 256, "h": 256, "seconds": 2})); c.Status != "pret" || c.Steps != 3 {
		t.Fatalf("%+v", c)
	}
	l := seen()
	if b, _ := json.Marshal(l[3]); !strings.Contains(string(b), `"--lora-model-dir"`) || !strings.Contains(string(b), `{"is_high_noise":true,"multiplier":1,"path":"o-edit/edit.gguf"}`) || !strings.Contains(string(b), `"high_noise_sample_params":{"sample_steps":1}`) {
		t.Errorf("%s", b)
	}
	a.call("DELETE", "/api/create/models/grand", nil, nil)
	last := l[2]
	req := last["req"].(map[string]any)
	if last["kind"] != "vid_gen" || req["video_frames"] != 49.0 || req["init_image"].(float64) < 1000 || req["sample_params"].(map[string]any)["custom_sigmas"] == nil {
		t.Errorf("%+v", last)
	}
	if l[1]["req"].(map[string]any)["ref_images"] == nil || l[0]["req"].(map[string]any)["embed_image_metadata"] != false {
		t.Errorf("%+v", l[:2])
	}
	args, _ := json.Marshal(last["args"])
	if !bytes.Contains(args, []byte(`"--diffusion-model"`)) || !bytes.Contains(args, []byte(`"--llm"`)) {
		t.Errorf("%s", args)
	}
	if _, err := os.Stat(filepath.Join(a.m.Dir, "atelier", "cle")); err == nil {
		t.Error("la clé du moteur reste sur le disque")
	}
	for n, o := range map[string]M{
		"photo d'ailleurs":  {"model": "edit", "prompt": "x", "from": "../../etc/passwd", "w": 256, "h": 256},
		"modèle sans image": {"model": "img", "prompt": "x", "from": img, "w": 256, "h": 256},
		"vidéo de départ":   {"model": "vid", "prompt": "x", "from": vid, "w": 256, "h": 256},
		"taille":            {"model": "img", "prompt": "x", "w": 250, "h": 256},
		"trop grand":        {"model": "img", "prompt": "x", "w": 4096, "h": 4096},
		"trop long":         {"model": "vid", "prompt": "x", "w": 256, "h": 256, "seconds": 60},
		"vide":              {"model": "img", "prompt": " ", "w": 256, "h": 256},
	} {
		if c, _ := a.call("POST", "/api/create", o, nil); c != 409 {
			t.Error(n, c)
		}
	}
	sp := a.s.Art.Space()
	i := slices.IndexFunc(sp.Items, func(x Taken) bool { return x.ID == "img" })
	if i < 0 || sp.Items[i].Size != 5 || sp.Items[i].Shared != 5 || !sp.Items[i].Whole || sp.Used != sp.Creations+5+7+5+5 {
		t.Errorf("%+v", sp)
	}
	// La partie commune reste tant qu'un autre modèle s'en sert.
	common := filepath.Join(a.m.Models, "creation", "o-commun", "texte.gguf")
	a.call("DELETE", "/api/create/models/img", nil, nil)
	if _, err := os.Stat(common); err != nil {
		t.Error("partie commune effacée trop tôt")
	}
	a.call("DELETE", "/api/create/models/edit", nil, nil)
	a.call("DELETE", "/api/create/models/vid", nil, nil)
	if _, err := os.Stat(common); err == nil {
		t.Error("partie commune oubliée")
	}
	a.call("DELETE", "/api/create/items/"+img, nil, nil)
	if c, _ := a.call("GET", "/api/create/items/"+img+"/file", nil, nil); c != 404 {
		t.Error(c)
	}
	again, err := NewStudio(a.m) // les créations survivent à un redémarrage
	must(t, err)
	if again.items[vid] == nil || again.items[img] != nil {
		t.Error("créations relues")
	}
}

func TestImageBlancheReprise(t *testing.T) {
	a, seen := studio(t, "FAUX_BLANC", "1")
	a.get("img")
	for range 2 {
		if c := a.end(a.order(M{"model": "img", "prompt": "x", "w": 256, "h": 256})); c.Status != "pret" {
			t.Fatalf("%+v", c)
		}
	}
	if n := len(seen()); n != 3 { // la seconde création part directement sur le bon réglage
		t.Error(n, "essais")
	}
}

func TestCreationArretee(t *testing.T) {
	a, _ := studio(t, "FAUX_PAS", "0.4")
	a.get("img")
	one, two := a.order(M{"model": "img", "prompt": "x", "w": 256, "h": 256}), a.order(M{"model": "img", "prompt": "y", "w": 256, "h": 256})
	wait(t, "première en cours", func() bool {
		return slices.ContainsFunc(a.s.Art.View().Items, func(c Creation) bool { return c.ID == one && c.Stage == "sampling" })
	})
	if c, _ := a.call("DELETE", "/api/create/models/img", nil, nil); c != 409 {
		t.Error("modèle effacé pendant qu'il sert", c)
	}
	a.call("POST", "/api/create/items/"+two+"/cancel", nil, nil)
	a.call("POST", "/api/create/items/"+one+"/cancel", nil, nil)
	if x, y := a.end(one), a.end(two); x.Status != "arrete" || y.Status != "arrete" {
		t.Error(x, y)
	}
}

func TestImagesOpenAI(t *testing.T) {
	a, _ := studio(t)
	a.get("img")
	var r struct {
		Data []struct {
			B string `json:"b64_json"`
		}
	}
	if c, s := a.call("POST", "/v1/images/generations", M{"model": "img", "prompt": "x", "size": "256x256", "n": 2}, &r); c != 200 || len(r.Data) != 2 {
		t.Fatal(c, s)
	}
	b, _ := base64.StdEncoding.DecodeString(r.Data[1].B)
	if _, err := png.Decode(bytes.NewReader(b)); err != nil {
		t.Error(err)
	}
	if c, _ := a.call("POST", "/v1/images/generations", M{"model": "vid", "prompt": "x"}, nil); c != 404 {
		t.Error(c)
	}
}

// Les choix faits pour un Mac de 16 Go, et pour une machine de 64 Go.
func TestChoixSelonLaMachine(t *testing.T) {
	s := &Studio{}
	small, big := hw.Machine{RAM: 16 << 30, Unified: true}, hw.Machine{RAM: 64 << 30, Unified: true}
	want := map[string]struct {
		file string
		disk bool
	}{"z-image-turbo": {"z_image_turbo-Q4_K.gguf", false}, "flux2-klein-4b": {"flux-2-klein-4b-Q8_0.gguf", false}, "flux3-klein": {"flux3-image-klein-Q4_K.gguf", false},
		"fastwan-5b": {"FastWan2.2-TI2V-5B-q6_k.gguf", false}, "wan22-5b": {"Wan2.2-TI2V-5B-Q6_K.gguf", false},
		"wan22-14b": {"LowNoise/Wan2.2-T2V-A14B-LowNoise-Q4_K_M.gguf", true}, "wan22-14b-image": {"LowNoise/Wan2.2-I2V-A14B-LowNoise-Q4_K_M.gguf", true},
		"ltx-2.3": {"distilled-1.1/ltx-2.3-22b-distilled-1.1-Q4_K_M.gguf", true}}
	for _, k := range Makers(tiny) {
		l, f := s.choose(&k, small)
		if w := want[k.ID]; !f.OK || f.Disk != w.disk || l[0].Path != w.file {
			t.Errorf("16 Go %s %s %+v", k.ID, l[0].Path, f)
		}
		if k.ID == "ltx-2.3" && f.Read != 8*l[0].Size {
			t.Error(f.Read)
		}
		if l, f = s.choose(&k, big); !f.OK || f.Disk {
			t.Errorf("64 Go %s %+v", k.ID, f)
		}
		if l, f = s.choose(&k, hw.Machine{RAM: 6 << 30, Unified: true}); f.OK && k.Kind == "video" {
			t.Errorf("6 Go %s %+v", k.ID, f)
		}
		homes := map[string]bool{} // deux fichiers ne se marchent jamais dessus
		for _, x := range l {
			if p := s.file(x); homes[p] {
				t.Error("même chemin", p)
			} else {
				homes[p] = true
			}
		}
		for _, x := range Shapes[k.Kind] {
			if x.W%32 != 0 || x.H%32 != 0 {
				t.Error(x)
			}
		}
	}
}

// Le modèle de texte et le modèle d'images se cèdent la mémoire.
func TestMemoirePartagee(t *testing.T) {
	a, _ := studio(t, "FAUX_PAS", "0.1")
	a.get("img")
	id := a.order(M{"model": "img", "prompt": "x", "w": 256, "h": 256})
	wait(t, "en cours", func() bool { return a.s.Art.View().Makers[0].Loaded })
	must(t, a.m.Unload(context.Background(), "")) // attend la fin au lieu de couper
	if c := a.end(id); c.Status != "pret" {
		t.Errorf("%+v", c)
	}
	if a.s.Art.View().Makers[0].Loaded {
		t.Error("toujours chargé")
	}
}

func TestDepotNonLisible(t *testing.T) {
	a, _ := studio(t)
	if c, s := a.call("GET", "/api/repo?name=Wan-AI/Wan2.2-Animate-14B", nil, nil); c != 409 || !strings.Contains(s, "page Créer") {
		t.Error(c, s)
	}
	var r struct{ Instead []string }
	if c, s := a.call("GET", "/api/repo?name=q/texte", nil, &r); c != 200 || !slices.Equal(r.Instead, []string{"q/texte-GGUF"}) {
		t.Error(c, s)
	}
}
