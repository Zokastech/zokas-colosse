// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zokastech/zokas-colosse/internal/engine"
	"github.com/zokastech/zokas-colosse/internal/hub"
)

type M = map[string]any

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wait(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(15 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatalf("%s : délai dépassé", what)
}

const commit = "0123456789abcdef0123456789abcdef01234567"

// face imite Hugging Face. cut coupe les connexions en plein fichier.
type face struct {
	*httptest.Server
	files map[string][]byte
	cut   atomic.Int64
	slow  atomic.Bool
	sent  atomic.Int64
	bad   atomic.Bool
}

func newFace(t *testing.T, files map[string][]byte) *face {
	f := &face{files: files}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/models/a/b-GGUF":
			_ = json.NewEncoder(w).Encode(M{"sha": commit})
		case strings.HasPrefix(r.URL.Path, "/api/models/a/b-GGUF/tree/"+commit):
			var l []M
			for n, b := range f.files {
				h := sha256.Sum256(b)
				l = append(l, M{"path": n, "size": len(b), "lfs": M{"oid": hex.EncodeToString(h[:])}})
			}
			_ = json.NewEncoder(w).Encode(l)
		case strings.HasPrefix(r.URL.Path, "/a/b-GGUF/resolve/"+commit+"/"):
			b := f.files[strings.TrimPrefix(r.URL.Path, "/a/b-GGUF/resolve/"+commit+"/")]
			if b == nil {
				http.NotFound(w, r)
				return
			}
			if f.bad.Load() && r.Header.Get("Range") != "" {
				b = bytes.Clone(b)
				b[len(b)-1] ^= 1
			}
			if r.Header.Get("Range") != "" && f.cut.Add(-1) >= 0 {
				w.Header().Set("Content-Length", "1000000")
				w.WriteHeader(206)
				_, _ = w.Write(b[:1000])
				panic(http.ErrAbortHandler)
			}
			if f.slow.Load() && r.Header.Get("Range") != "" {
				select {
				case <-time.After(300 * time.Millisecond):
				case <-r.Context().Done():
				}
			}
			http.ServeContent(count{w, &f.sent}, r, "x", time.Time{}, bytes.NewReader(b))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

type count struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (c count) Write(b []byte) (int, error) { c.n.Add(int64(len(b))); return c.ResponseWriter.Write(b) }

type app struct {
	*httptest.Server
	t *testing.T
	m *Manager
	s *Server
}

func manager(t *testing.T, dir string, f *face) *Manager {
	m, err := NewManager(dir, filepath.Join(dir, "modeles"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	must(t, err)
	m.Hub.Base, m.Hub.HTTP, m.Hub.Retry = f.URL, f.Client(), time.Millisecond
	return m
}

func start(t *testing.T, dir string, f *face) *app {
	m := manager(t, dir, f)
	art, err := NewStudio(m)
	must(t, err)
	s := &Server{M: m, Art: art, Beat: 40 * time.Millisecond}
	a := &app{Server: httptest.NewServer(s.Handler()), t: t, m: m, s: s}
	m.Start()
	art.Start()
	t.Cleanup(func() { a.Close(); m.Close() })
	return a
}

func (a *app) call(method, path string, in, out any, hdr ...string) (int, string) {
	a.t.Helper()
	b, _ := json.Marshal(in)
	r, _ := http.NewRequest(method, a.URL+path, bytes.NewReader(b))
	r.Header.Set("X-Colosse", "1")
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i] == "Host" {
			r.Host = hdr[i+1]
		} else if hdr[i+1] == "" {
			r.Header.Del(hdr[i])
		} else {
			r.Header.Set(hdr[i], hdr[i+1])
		}
	}
	res, err := a.Client().Do(r)
	must(a.t, err)
	defer res.Body.Close()
	x, _ := io.ReadAll(res.Body)
	if out != nil {
		_ = json.Unmarshal(x, out)
	}
	return res.StatusCode, string(x)
}

func (a *app) add(quant string) string {
	a.t.Helper()
	var r struct{ ID string }
	if c, s := a.call("POST", "/api/models", M{"repo": "a/b-GGUF", "quant": quant}, &r); c != 200 {
		a.t.Fatal(c, s)
	}
	defer func() {
		if v := a.view(r.ID); v.Status != "pret" {
			a.t.Logf("%s %s %d", v.Status, v.Error, v.Done)
		}
	}()
	wait(a.t, "modèle prêt", func() bool { return a.view(r.ID).Status == "pret" })
	return r.ID
}

func (a *app) view(id string) View {
	for _, v := range a.m.State().Models {
		if v.ID == id {
			return v
		}
	}
	return View{}
}

func fixture(t *testing.T, name string) []byte {
	dir := os.Getenv("COLOSSE_TEST_MODELS")
	if dir == "" {
		t.Skip("COLOSSE_TEST_MODELS : dossier des modèles fabriqués par tools/faux_modele.py")
	}
	b, err := os.ReadFile(filepath.Join(dir, name))
	must(t, err)
	return b
}

// script fabrique un faux moteur, pour provoquer les pannes à volonté.
func script(t *testing.T, body string) {
	if runtime.GOOS == "windows" {
		t.Skip("faux moteur en shell")
	}
	p := filepath.Join(t.TempDir(), "llama-server")
	must(t, os.WriteFile(p, []byte("#!/usr/bin/env python3\n"+body), 0o755))
	t.Setenv("COLOSSE_ENGINE", p)
}

// ---- Téléchargement ----

func TestTelechargementCoupeEtRepris(t *testing.T) {
	b := fixture(t, "moe.gguf") // deux blocs
	f := newFace(t, map[string][]byte{"b-Q4_K_M.gguf": b, "mmproj-b-Q8_0.gguf": {1}, "b-Q8_0-00001-of-00002.gguf": b})
	f.cut.Store(5)
	a := start(t, t.TempDir(), f)
	var vs []Offer
	a.call("GET", "/api/repo?name=https://huggingface.co/a/b-GGUF/tree/main", nil, &vs)
	if len(vs) != 1 || vs[0].Quant != "Q4_K_M" { // ni projecteur d'images, ni version incomplète
		t.Fatalf("%+v", vs)
	}
	id := a.add("Q4_K_M")
	if id != "b-q4-k-m" {
		t.Error(id)
	}
	got, err := os.ReadFile(filepath.Join(a.m.Models, id, "b-Q4_K_M.gguf"))
	must(t, err)
	if !bytes.Equal(got, b) {
		t.Fatal("contenu différent")
	}
	v := a.view(id)
	if v.Info.Experts != 8 || v.Info.Expert == 0 || !v.Info.Tools || v.Info.Fixed+v.Info.Expert > int64(len(b)) {
		t.Errorf("%+v", v.Info)
	}
}

func TestRepriseApresArret(t *testing.T) {
	b := fixture(t, "moe.gguf")
	big := append(bytes.Clone(b), make([]byte, 10*hub.Block)...)
	f := newFace(t, map[string][]byte{"b-Q4_K_M.gguf": big})
	dir := t.TempDir()
	f.slow.Store(true)
	m := manager(t, dir, f)
	m.Start()
	id, err := m.Add(context.Background(), "a/b-GGUF", "Q4_K_M")
	must(t, err)
	v := m.list[id].Variant
	wait(t, "premiers blocs", func() bool { h := hub.Have(m.dir(id), v); return h > 0 && h < v.Size })
	m.Close() // comme une fermeture de l'ordinateur
	have := hub.Have(m.dir(id), v)
	f.slow.Store(false)
	f.sent.Store(0)
	a := start(t, dir, f)
	wait(t, "reprise seule", func() bool { return a.view(id).Status == "pret" })
	if n := f.sent.Load(); n > v.Size-have+1000 {
		t.Errorf("déjà reçu, puis retéléchargé : %d octets au lieu de %d", n, v.Size-have)
	}
}

func TestFichierAbime(t *testing.T) {
	f := newFace(t, map[string][]byte{"b-Q4_K_M.gguf": fixture(t, "moe.gguf")})
	f.bad.Store(true)
	a := start(t, t.TempDir(), f)
	var r struct{ ID string }
	a.call("POST", "/api/models", M{"repo": "a/b-GGUF", "quant": "Q4_K_M"}, &r)
	wait(t, "refus", func() bool { return a.view(r.ID).Status == "erreur" })
	if v := a.view(r.ID); !strings.Contains(v.Error, "empreinte") || v.Done != 0 {
		t.Fatalf("%+v", v)
	}
	if _, err := os.Stat(filepath.Join(a.m.Models, r.ID, "b-Q4_K_M.gguf")); err == nil {
		t.Fatal("fichier abîmé gardé")
	}
	f.bad.Store(false)
	a.call("POST", "/api/models/"+r.ID+"/resume", nil, nil)
	wait(t, "second essai", func() bool { return a.view(r.ID).Status == "pret" })
	if c, _ := a.call("DELETE", "/api/models/"+r.ID, nil, nil); c != 200 {
		t.Fatal(c)
	}
	if _, err := os.Stat(filepath.Join(a.m.Models, r.ID)); err == nil {
		t.Error("dossier non effacé")
	}
}

// ---- Moteur ----

func TestInstallation(t *testing.T) {
	if strconv.IntSize == 32 {
		t.Skip("aucun moteur publié en 32 bits")
	}
	pack := func(name, link string) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		w := tar.NewWriter(z)
		_ = w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: 2, Typeflag: tar.TypeReg})
		_, _ = w.Write([]byte("ok"))
		if link != "" {
			_ = w.WriteHeader(&tar.Header{Name: "x/lib.so", Linkname: link, Typeflag: tar.TypeSymlink})
		}
		_, _ = w.Close(), z.Close()
		return b.Bytes()
	}
	for _, c := range []struct {
		name, digest, tag, want string
		file                    []byte
	}{
		{"bon", "", "b13500", "", pack("llama-b13500/llama-server", "libggml.so.1")},
		{"empreinte fausse", "sha256:00", "b13500", "empreinte", pack("x/llama-server", "")},
		{"sans empreinte", "-", "b13500", "Aucune version", pack("x/llama-server", "")},
		{"trop ancien", "", "b9000", "Aucune version", pack("x/llama-server", "")},
		{"chemin piégé", "", "b13500", "chemin interdit", pack("../../evil", "")},
		{"lien piégé", "", "b13500", "lien interdit", pack("x/llama-server", "/etc/passwd")},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := sha256.Sum256(c.file)
			d := map[string]string{"": "sha256:" + hex.EncodeToString(h[:]), "-": ""}
			dig, ok := d[c.digest]
			if !ok {
				dig = c.digest
			}
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/f" {
					_, _ = w.Write(c.file)
					return
				}
				var as []M
				for _, s := range []string{"macos-arm64", "macos-x64", "ubuntu-x64", "ubuntu-arm64", "ubuntu-vulkan-x64", "ubuntu-vulkan-arm64"} {
					as = append(as, M{"name": "llama-" + c.tag + "-bin-" + s + ".tar.gz", "browser_download_url": srv.URL + "/f", "digest": dig, "size": len(c.file)})
				}
				_ = json.NewEncoder(w).Encode([]M{{"tag_name": c.tag, "assets": as}})
			}))
			defer srv.Close()
			i := engine.NewInstaller(filepath.Join(t.TempDir(), "moteur"))
			i.API = srv.URL
			err := i.Install(context.Background(), func(string) {})
			p, n := i.Path()
			if c.want == "" && (err != nil || p == "" || n != 13500) || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want) || p != "") {
				t.Fatalf("%v %q", err, p)
			}
		})
	}
}

func chat(a *app, id string, stream bool, ctx context.Context) (int, string) {
	b, _ := json.Marshal(M{"model": id, "stream": stream, "max_tokens": 24, "messages": []M{{"role": "user", "content": "Bonjour"}}})
	r, _ := http.NewRequestWithContext(ctx, "POST", a.URL+"/v1/chat/completions", bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	res, err := a.Client().Do(r)
	if err != nil {
		return 0, err.Error()
	}
	defer res.Body.Close()
	x, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(x)
}

// TestVraiMoteur passe par le vrai llama-server, avec des modèles aléatoires.
func TestVraiMoteur(t *testing.T) {
	bin := os.Getenv("COLOSSE_TEST_ENGINE")
	if bin == "" {
		t.Skip("COLOSSE_TEST_ENGINE : chemin d'un llama-server")
	}
	t.Setenv("COLOSSE_ENGINE", bin)
	f := newFace(t, map[string][]byte{"b-Q4_K_M.gguf": fixture(t, "moe.gguf"), "b-Q8_0.gguf": fixture(t, "dense.gguf")})
	a := start(t, t.TempDir(), f)
	one, two := a.add("Q4_K_M"), a.add("Q8_0")
	ctx := context.Background()
	c, s := chat(a, one, true, ctx)
	if c != 200 || !strings.Contains(s, "data: [DONE]") || !strings.Contains(s, ": patience") {
		t.Fatalf("%d %.600s", c, s)
	}
	if v := a.view(one); !v.Loaded || v.Speed <= 0 || v.Busy {
		t.Errorf("%+v", v)
	}
	var l struct{ Data []M }
	a.call("GET", "/v1/models", nil, &l)
	if len(l.Data) != 2 || l.Data[0]["context_length"].(float64) != 32768 || l.Data[0]["supports_tools"] != true {
		t.Errorf("%+v", l)
	}
	// Dix demandes mêlées sur deux modèles : chacune reçoit sa réponse entière.
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			id := []string{one, two}[i%2]
			if c, s := chat(a, id, i%3 == 0, ctx); c != 200 || !strings.Contains(s, "finish_reason") || strings.Contains(s, `"error"`) {
				t.Errorf("%s : %d %.300s", id, c, s)
			}
		})
	}
	wg.Wait()
	if c, _ := a.call("PUT", "/api/models/"+one, M{"context": 4096}, nil); c != 200 {
		t.Error(c)
	}
	if c, s := a.call("PUT", "/api/models/"+one, M{"context": 99999999}, nil); c != 409 {
		t.Error(c, s)
	}
	a.call("POST", "/api/models/"+one+"/load", nil, nil)
	if !strings.Contains(strings.Join(a.m.EngineLog(), "\n"), "-c 4096") {
		t.Error("contexte ignoré")
	}
	a.call("POST", "/api/unload", nil, nil)
	if a.view(one).Loaded {
		t.Error("toujours chargé")
	}
	// Un fichier abîmé est signalé tout de suite, sans essais inutiles.
	p := filepath.Join(a.m.Models, two, "b-Q8_0.gguf")
	st, _ := os.Stat(p)
	must(t, os.WriteFile(p, make([]byte, st.Size()), 0o644))
	if c, s := chat(a, two, false, ctx); c != 503 || !strings.Contains(s, "abîmé") {
		t.Errorf("%d %s", c, s)
	}
}

const fake = `
import sys, os, json, time, http.server
a = sys.argv
port = int(a[a.index("--port")+1])
MODE = %q
if MODE == "oom" and "-ngl" not in a:
    print("ggml_metal: error: failed to allocate buffer, size = 9000 MiB"); sys.exit(1)
if MODE == "arch":
    open(os.environ["TRACE"], "a").write("x"); print("error loading model: unknown model architecture: 'zz9'"); sys.exit(1)
time.sleep(0.3)
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self, *x): pass
    def do_GET(self): self.send_response(200); self.end_headers(); self.wfile.write(b"{}")
    def do_POST(self):
        assert self.headers["Authorization"] == "Bearer " + os.environ["LLAMA_API_KEY"]
        self.rfile.read(int(self.headers["Content-Length"]))
        self.send_response(200); self.send_header("Content-Type", "text/event-stream"); self.end_headers()
        for i in range(8):
            self.wfile.write(b'data: {"choices":[{"delta":{"content":"m%%d"}}]}\n\n' %% i); self.wfile.flush(); time.sleep(0.08)
            if MODE == "crash" and i == 2: os._exit(9)
        self.wfile.write(b"data: [DONE]\n\n")
http.server.ThreadingHTTPServer(("127.0.0.1", port), H).serve_forever()
`

func TestMemoireInsuffisante(t *testing.T) {
	script(t, fmt.Sprintf(fake, "oom"))
	a := start(t, t.TempDir(), newFace(t, map[string][]byte{"b-Q4_K_M.gguf": fixture(t, "moe.gguf")}))
	id := a.add("Q4_K_M")
	if c, s := chat(a, id, true, context.Background()); c != 200 || !strings.Contains(s, "m7") {
		t.Fatalf("%d %s", c, s)
	}
	if n := len(a.m.cur.proc.Tries); n != 2 {
		t.Errorf("%d essais abandonnés", n)
	}
}

func TestFamilleInconnue(t *testing.T) {
	tr := filepath.Join(t.TempDir(), "n")
	t.Setenv("TRACE", tr)
	script(t, fmt.Sprintf(fake, "arch"))
	a := start(t, t.TempDir(), newFace(t, map[string][]byte{"b-Q4_K_M.gguf": fixture(t, "moe.gguf")}))
	id := a.add("Q4_K_M")
	c, s := chat(a, id, true, context.Background())
	if c != 200 && c != 503 || !strings.Contains(s, "Mettez le moteur à jour") {
		t.Fatalf("%d %s", c, s)
	}
	if b, _ := os.ReadFile(tr); len(b) != 1 {
		t.Errorf("%d essais", len(b))
	}
	if a.m.State().Fail == "" {
		t.Error("échec invisible dans l'interface")
	}
}

func TestPanneEnPleineReponse(t *testing.T) {
	script(t, fmt.Sprintf(fake, "crash"))
	a := start(t, t.TempDir(), newFace(t, map[string][]byte{"b-Q4_K_M.gguf": fixture(t, "moe.gguf")}))
	id := a.add("Q4_K_M")
	for range 2 { // la seconde demande recharge le moteur
		if _, s := chat(a, id, true, context.Background()); !strings.Contains(s, "m2") || !strings.Contains(s, "arrêté pendant la réponse") || strings.Contains(s, "[DONE]") {
			t.Fatal(s)
		}
	}
}

func TestChangementSansCouper(t *testing.T) {
	script(t, fmt.Sprintf(fake, "ok"))
	b := fixture(t, "moe.gguf")
	a := start(t, t.TempDir(), newFace(t, map[string][]byte{"b-Q4_K_M.gguf": b, "b-Q8_0.gguf": append(bytes.Clone(b), 0)}))
	one, two := a.add("Q4_K_M"), a.add("Q8_0")
	a.call("POST", "/api/models/"+one+"/load", nil, nil)
	first := make(chan string, 1)
	go func() { _, s := chat(a, one, true, context.Background()); first <- s }()
	wait(t, "réponse commencée", func() bool { return a.view(one).Busy })
	if _, s := chat(a, two, true, context.Background()); !strings.Contains(s, "[DONE]") {
		t.Error(s)
	}
	if s := <-first; !strings.Contains(s, "m7") || !strings.Contains(s, "[DONE]") {
		t.Errorf("réponse coupée : %s", s)
	}
	// Un client parti libère le modèle.
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(150 * time.Millisecond); cancel() }()
	chat(a, two, true, ctx)
	wait(t, "libéré", func() bool { return !a.view(two).Busy })
}

func TestMiseAuRepos(t *testing.T) {
	script(t, fmt.Sprintf(fake, "ok"))
	dir := t.TempDir()
	engine.PidFile = filepath.Join(dir, "pid")
	defer func() { engine.PidFile = "" }()
	m := manager(t, dir, newFace(t, map[string][]byte{"b-Q4_K_M.gguf": fixture(t, "moe.gguf")}))
	m.Idle = 200 * time.Millisecond
	m.Start()
	defer m.Close()
	id, err := m.Add(context.Background(), "a/b-GGUF", "Q4_K_M")
	must(t, err)
	wait(t, "prêt", func() bool { return m.State().Models[0].Status == "pret" })
	_, free, err := m.Acquire(context.Background(), id, false)
	must(t, err)
	time.Sleep(500 * time.Millisecond)
	if !m.State().Models[0].Loaded {
		t.Fatal("déchargé pendant l'usage")
	}
	if _, err := os.Stat(engine.PidFile); err != nil {
		t.Error("moteur non suivi")
	}
	free()
	wait(t, "repos", func() bool { return !m.State().Models[0].Loaded })
	wait(t, "trace du moteur effacée", func() bool { _, err := os.Stat(engine.PidFile); return err != nil })
}

// ---- Accès ----

func TestAcces(t *testing.T) {
	a := start(t, t.TempDir(), newFace(t, nil))
	for _, c := range []struct {
		what string
		code int
		hdr  []string
	}{
		{"normal", 200, nil},
		{"nom d'hôte détourné", 403, []string{"Host", "pirate.example"}},
		{"depuis un conteneur Podman", 200, []string{"Host", "host.containers.internal:17900"}},
		{"depuis un conteneur Docker", 200, []string{"Host", "host.docker.internal:17900"}},
		{"nom voisin", 403, []string{"Host", "host.containers.internal.pirate.example"}},
		{"page étrangère", 403, []string{"Origin", "https://pirate.example"}},
		{"sans en-tête", 403, []string{"X-Colosse", ""}},
	} {
		if n, s := a.call("POST", "/api/unload", nil, nil, c.hdr...); n != c.code {
			t.Errorf("%s : %d %s", c.what, n, s)
		}
	}
	a.s.Key = "une-cle-assez-longue-pour-servir"
	if n, _ := a.call("GET", "/v1/models", nil, nil); n != 401 {
		t.Errorf("sans clé : %d", n)
	}
	if n, _ := a.call("GET", "/v1/models", nil, nil, "Authorization", "Bearer "+a.s.Key); n != 200 {
		t.Errorf("avec clé : %d", n)
	}
	if n, _ := a.call("GET", "/", nil, nil); n != 200 {
		t.Errorf("page : %d", n)
	}
	a.s.Key = ""
	if n, _ := a.call("GET", "/api/repo?name=https://exemple.fr/a/b", nil, nil); n != 409 {
		t.Errorf("autre site : %d", n)
	}
	if n, _ := chat(a, "inconnu", true, context.Background()); n != 404 {
		t.Errorf("modèle inconnu : %d", n)
	}
}

func TestDiscussions(t *testing.T) {
	dir := t.TempDir()
	a := start(t, dir, newFace(t, nil))
	var l []chatHead
	if n, s := a.call("GET", "/api/chats", nil, &l); n != 200 || strings.TrimSpace(s) != "[]" {
		t.Fatalf("vide : %d %s", n, s)
	}
	for _, id := range []string{"aaaaaaaa", "bbbbbbbb"} {
		if n, s := a.call("PUT", "/api/chats/"+id, M{"title": "Titre " + id, "model": "m", "messages": []M{{"role": "user", "content": "é<b>"}}}, nil); n != 200 {
			t.Fatalf("%d %s", n, s)
		}
		time.Sleep(3 * time.Millisecond)
	}
	must(t, os.WriteFile(filepath.Join(dir, "discussions", "cccccccc.json"), []byte("{abîmé"), 0o600))
	a.call("GET", "/api/chats", nil, &l)
	if len(l) != 2 || l[0].ID != "bbbbbbbb" || l[0].Title != "Titre bbbbbbbb" {
		t.Fatalf("%+v", l)
	}
	if st, err := os.Stat(filepath.Join(dir, "discussions")); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o700 {
		t.Fatalf("%v %v", st, err)
	}
	var c struct{ Messages []struct{ Content string } }
	a.call("GET", "/api/chats/aaaaaaaa", nil, &c)
	if len(c.Messages) != 1 || c.Messages[0].Content != "é<b>" {
		t.Fatalf("%+v", c)
	}
	for _, id := range []string{"..%2f..%2fetat", "court", "AAAAAAAA", "dddddddd"} {
		if n, _ := a.call("GET", "/api/chats/"+id, nil, nil); n != 404 {
			t.Errorf("%s : %d", id, n)
		}
	}
	if n, _ := a.call("PUT", "/api/chats/..%2fetat", M{}, nil); n != 404 {
		t.Errorf("écriture hors du dossier : %d", n)
	}
	if n, _ := a.call("PUT", "/api/chats/aaaaaaaa", nil, nil); n != 409 {
		t.Errorf("discussion vide : %d", n)
	}
	if n, _ := a.call("DELETE", "/api/chats/aaaaaaaa", nil, nil); n != 200 {
		t.Errorf("suppression : %d", n)
	}
	if n, _ := a.call("GET", "/api/chats/aaaaaaaa", nil, nil); n != 404 {
		t.Errorf("après suppression : %d", n)
	}
}

// ---- Images ----

func ask(a *app, path string, body M) (int, string) {
	return a.call("POST", path, body, nil)
}

func picture(kind string) []M {
	return []M{{"role": "user", "content": []M{{"type": kind, "image_url": M{"url": "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8Dwn4EIwDiqEAAhjQf/m1jUCgAAAABJRU5ErkJggg=="}}, {"type": "text", "text": "Que vois-tu ?"}}}}
}

func TestDemandeAvecImage(t *testing.T) {
	for s, want := range map[string]bool{
		`{"messages":[{"role":"user","content":"image_url"}]}`:                                           false,
		`{"messages":[{"role":"user","content":[{"type":"text","text":"\"type\":\"image\""}]}]}`:         false,
		`{"messages":[{"role":"user","content":[{"type":"text"},{"type":"image_url"}]}]}`:                true,
		`{"messages":[{"role":"user","content":[{"type":"tool_result","content":[{"type":"image"}]}]}]}`: true,
		`{"input":"bonjour"}`: false,
		`{"input":[{"type":"message","role":"user","content":[{"type":"input_image"}]}]}`: true,
		`{"messages":[{"role":"assistant","content":null}]}`:                              false,
	} {
		if hasImage([]byte(s)) != want {
			t.Errorf("%s : attendu %v", s, want)
		}
	}
}

// TestImages : le complément se télécharge à la demande, n'est chargé qu'à la
// première image, et disparaît avec le modèle.
func TestImages(t *testing.T) {
	bin := os.Getenv("COLOSSE_TEST_ENGINE")
	if bin == "" {
		t.Skip("COLOSSE_TEST_ENGINE : chemin d'un llama-server")
	}
	t.Setenv("COLOSSE_ENGINE", bin)
	eye := fixture(t, "mmproj.gguf")
	f := newFace(t, map[string][]byte{"b-Q4_K_M.gguf": fixture(t, "moe.gguf"), "mmproj-b-Q8_0.gguf": eye, "mmproj-b-F32.gguf": append(bytes.Clone(eye), 0)})
	dir := t.TempDir()
	a := start(t, dir, f)
	id := a.add("Q4_K_M")
	log := func() string { return strings.Join(a.m.EngineLog(), "\n") }
	req := M{"model": id, "max_tokens": 8, "messages": picture("image_url")}
	if c, s := ask(a, "/v1/chat/completions", req); c != 503 || !strings.Contains(s, "Lire les images") {
		t.Fatalf("sans complément : %d %s", c, s)
	}
	if c, s := ask(a, "/api/models/"+id+"/images/find", nil); c != 200 {
		t.Fatal(c, s)
	}
	if i := a.view(id).Images; i.Status != "pause" || i.Size != int64(len(eye)) || i.Done != 0 {
		t.Fatalf("recherche seule : %+v", i)
	}
	f.bad.Store(true)
	ask(a, "/api/models/"+id+"/images", nil)
	wait(t, "complément abîmé refusé", func() bool { return a.view(id).Images.Status == "erreur" })
	f.bad.Store(false)
	ask(a, "/api/models/"+id+"/images", nil)
	wait(t, "complément prêt", func() bool { return a.view(id).Images.Status == "pret" })
	if v := a.view(id); v.Status != "pret" || v.WantVision {
		t.Errorf("%+v", v)
	}
	if c, s := chat(a, id, false, context.Background()); c != 200 || strings.Contains(log(), "--mmproj") {
		t.Errorf("texte seul : %d %.200s", c, s)
	}
	if c, s := ask(a, "/v1/chat/completions", req); c != 200 || !strings.Contains(s, "choices") || !strings.Contains(log(), "--mmproj") {
		t.Fatalf("image : %d %.400s", c, s)
	}
	one := a.m.cur.proc
	if c, _ := chat(a, id, false, context.Background()); c != 200 || a.m.cur.proc != one {
		t.Error("rechargé pour rien après une image")
	}
	var l struct{ Data []M }
	a.call("GET", "/v1/models", nil, &l)
	if l.Data[0]["supports_images"] != true {
		t.Errorf("%+v", l)
	}
	if c, _ := a.call("DELETE", "/api/models/"+id, nil, nil); c != 200 {
		t.Error(c)
	}
	if _, err := os.Stat(filepath.Join(a.m.Models, id)); err == nil {
		t.Error("dossier gardé après suppression")
	}
}

func TestModeleSansImages(t *testing.T) {
	script(t, fmt.Sprintf(fake, "ok"))
	a := start(t, t.TempDir(), newFace(t, map[string][]byte{"b-Q4_K_M.gguf": fixture(t, "moe.gguf")}))
	id := a.add("Q4_K_M")
	if c, s := ask(a, "/api/models/"+id+"/images", nil); c != 200 || a.view(id).Images.Status != "absent" {
		t.Fatalf("%d %s %+v", c, s, a.view(id).Images)
	}
	if c, s := ask(a, "/v1/chat/completions", M{"model": id, "messages": picture("image_url")}); c != 503 || !strings.Contains(s, "ne sait pas lire les images") {
		t.Errorf("%d %s", c, s)
	}
}
