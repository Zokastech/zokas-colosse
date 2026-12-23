// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zokastech/zokas-colosse/internal/hub"
	"github.com/zokastech/zokas-colosse/internal/plan"
)

var Version = "dev"

//go:embed web
var webFS embed.FS

type Server struct {
	M     *Manager
	Art   *Studio
	Key   string // exigée si COLOSSE écoute hors de cette machine
	Hosts []string
	Beat  time.Duration // intervalle des signes de vie pendant l'attente
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// refuse suit la forme d'erreur d'OpenAI, comprise par tous ses clients.
func refuse(w http.ResponseWriter, code int, msg string) {
	reply(w, code, map[string]any{"error": map[string]any{"message": msg, "type": "colosse", "code": code}})
}

// guard bloque les pages web étrangères : nom d'hôte détourné, requête forgée.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.Trim(host, "[]")
		// Les deux derniers noms désignent cette machine, vue d'un conteneur (Podman, Docker).
		ok := host == "localhost" || net.ParseIP(host) != nil || host == "host.containers.internal" || host == "host.docker.internal"
		for _, h := range s.Hosts {
			ok = ok || strings.EqualFold(h, host)
		}
		if o := r.Header.Get("Origin"); o != "" {
			u, err := url.Parse(o)
			ok = ok && err == nil && u.Host == r.Host
		}
		if !ok {
			refuse(w, 403, "Adresse refusée.")
			return
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		api := strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/v1/")
		if api && s.Key != "" {
			got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if subtle.ConstantTimeCompare([]byte(got), []byte(s.Key)) != 1 {
				refuse(w, 401, "Clé absente ou incorrecte.")
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != "GET" && r.Header.Get("X-Colosse") == "" {
			refuse(w, 403, "En-tête X-Colosse manquant.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")
	mux.Handle("GET /", http.FileServerFS(sub))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
	act := func(pat string, f func(r *http.Request) (any, error)) {
		mux.HandleFunc(pat, func(w http.ResponseWriter, r *http.Request) {
			limit := int64(1 << 20)
			if strings.HasPrefix(r.URL.Path, "/api/chats/") {
				limit = 64 << 20
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			v, err := f(r)
			if err != nil {
				code := 409
				if errors.Is(err, errMissing) || errors.Is(err, errNoChat) || errors.Is(err, errNoCreation) {
					code = 404
				}
				refuse(w, code, err.Error())
				return
			}
			if v == nil {
				v = map[string]bool{"ok": true}
			}
			reply(w, 200, v)
		})
	}
	m := s.M
	act("GET /api/state", func(*http.Request) (any, error) { return m.State(), nil })
	act("GET /api/catalogue", func(*http.Request) (any, error) { return Catalogue, nil })
	act("GET /api/log", func(*http.Request) (any, error) { return m.EngineLog(), nil })
	c := &chats{dir: filepath.Join(m.Dir, "discussions")}
	act("GET /api/chats", func(*http.Request) (any, error) { return c.list() })
	act("GET /api/chats/{id}", func(r *http.Request) (any, error) { return c.get(r.PathValue("id")) })
	act("PUT /api/chats/{id}", func(r *http.Request) (any, error) { return nil, c.put(r.PathValue("id"), r) })
	act("DELETE /api/chats/{id}", func(r *http.Request) (any, error) { return nil, c.remove(r.PathValue("id")) })
	act("GET /api/repo", func(r *http.Request) (any, error) {
		repo, err := hub.Repo(r.URL.Query().Get("name"))
		if err != nil {
			return nil, err
		}
		// Sans cela, un modèle vidéo serait refusé pour une mauvaise raison, ou
		// téléchargé pour rien.
		if k, err := m.Hub.Media(r.Context(), repo); err != nil {
			return nil, err
		} else if k != "" {
			return nil, errors.New(media[k])
		}
		vs, err := m.Hub.Variants(r.Context(), repo)
		if err != nil {
			return nil, err
		}
		if len(vs) == 0 {
			if l := m.Hub.Converted(r.Context(), repo); len(l) > 0 {
				return map[string]any{"instead": l}, nil
			}
			return nil, errors.New("Ce dépôt ne contient aucun modèle au format GGUF, le seul que le moteur sait lire, et aucune version convertie n'est publiée.")
		}
		out := make([]Offer, len(vs))
		for i, v := range vs {
			out[i] = Offer{Variant: v, ID: v.ID()}
		}
		return out, nil
	})
	act("GET /api/plan", func(r *http.Request) (any, error) {
		repo, err := hub.Repo(r.URL.Query().Get("name"))
		if err != nil {
			return nil, err
		}
		vs, err := m.Hub.Variants(r.Context(), repo)
		if err != nil {
			return nil, err
		}
		for _, v := range vs {
			if v.Quant == r.URL.Query().Get("quant") {
				return m.offer(r.Context(), v, m.Machine())
			}
		}
		return nil, errMissing
	})
	act("POST /api/recommend", func(r *http.Request) (any, error) { return m.Recommend(r.Context()) })
	act("POST /api/measure", func(r *http.Request) (any, error) {
		v, err := m.Measure(r.Context())
		return map[string]float64{"disk_speed": v}, err
	})
	act("POST /api/models", func(r *http.Request) (any, error) {
		var in struct{ Repo, Quant string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, err
		}
		repo, err := hub.Repo(in.Repo)
		if err != nil {
			return nil, err
		}
		id, err := m.Add(r.Context(), repo, in.Quant)
		return map[string]string{"id": id}, err
	})
	act("POST /api/models/{id}/pause", func(r *http.Request) (any, error) { return nil, m.Pause(r.PathValue("id")) })
	act("POST /api/models/{id}/resume", func(r *http.Request) (any, error) { return nil, m.Resume(r.PathValue("id")) })
	act("POST /api/models/{id}/load", func(r *http.Request) (any, error) {
		_, release, err := m.Acquire(r.Context(), r.PathValue("id"), false)
		if err == nil {
			release()
		}
		return nil, err
	})
	act("POST /api/models/{id}/images", func(r *http.Request) (any, error) { return nil, m.FindVision(r.Context(), r.PathValue("id"), true) })
	act("POST /api/models/{id}/images/find", func(r *http.Request) (any, error) { return nil, m.FindVision(r.Context(), r.PathValue("id"), false) })
	act("DELETE /api/models/{id}/images", func(r *http.Request) (any, error) { return nil, m.StopVision(r.PathValue("id")) })
	act("PUT /api/models/{id}", func(r *http.Request) (any, error) {
		var in struct{ Context int }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, err
		}
		id := r.PathValue("id")
		if err := m.SetContext(id, in.Context); err != nil {
			return nil, err
		}
		return nil, m.Unload(r.Context(), id)
	})
	act("DELETE /api/models/{id}", func(r *http.Request) (any, error) { return nil, m.Remove(r.Context(), r.PathValue("id")) })
	act("POST /api/unload", func(r *http.Request) (any, error) { return nil, m.Unload(r.Context(), "") })
	a := s.Art
	act("GET /api/space", func(*http.Request) (any, error) { return a.Space(), nil })
	act("POST /api/space/release", func(r *http.Request) (any, error) {
		n, err := a.Release(r.Context())
		return map[string]int64{"freed": n}, err
	})
	act("DELETE /api/space/engines", func(r *http.Request) (any, error) { return nil, a.CleanEngines(r.Context()) })
	act("GET /api/create", func(*http.Request) (any, error) { return a.View(), nil })
	act("POST /api/create", func(r *http.Request) (any, error) {
		var o Order
		if err := json.NewDecoder(r.Body).Decode(&o); err != nil {
			return nil, errors.New("Demande illisible.")
		}
		ids, err := a.Ask(o)
		return map[string]any{"ids": ids}, err
	})
	act("POST /api/create/items/{id}/cancel", func(r *http.Request) (any, error) { return nil, a.Cancel(r.PathValue("id")) })
	act("DELETE /api/create/items/{id}", func(r *http.Request) (any, error) { return nil, a.Delete(r.Context(), r.PathValue("id")) })
	act("POST /api/create/models/{id}", func(r *http.Request) (any, error) { return nil, a.Add(r.PathValue("id")) })
	act("POST /api/create/models/{id}/pause", func(r *http.Request) (any, error) { return nil, a.Pause(r.PathValue("id")) })
	act("DELETE /api/create/models/{id}", func(r *http.Request) (any, error) { return nil, a.Remove(r.Context(), r.PathValue("id")) })
	act("POST /api/create/engine", func(r *http.Request) (any, error) {
		if err := m.Unload(r.Context(), ""); err != nil {
			return nil, err
		}
		defer m.note("")
		return nil, a.Inst.Install(r.Context(), m.note)
	})
	mux.HandleFunc("GET /api/create/items/{id}/file", func(w http.ResponseWriter, r *http.Request) {
		p, err := a.File(r.Context(), r.PathValue("id"), r.URL.Query().Get("format") == "mp4")
		if err != nil {
			code := 409
			if errors.Is(err, errNoCreation) {
				code = 404
			}
			refuse(w, code, err.Error())
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		w.Header().Set("Content-Type", map[string]string{".png": "image/png", ".webm": "video/webm", ".mp4": "video/mp4"}[filepath.Ext(p)])
		http.ServeFile(w, r, p)
	})
	mux.HandleFunc("POST /v1/images/generations", s.images)
	act("POST /api/engine", func(r *http.Request) (any, error) {
		if err := m.Unload(r.Context(), ""); err != nil {
			return nil, err
		}
		defer m.note("")
		return nil, m.Inst.Install(r.Context(), m.note)
	})

	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, _ *http.Request) {
		out := []map[string]any{}
		for _, v := range m.State().Models {
			if v.Status == "pret" && v.Plan.Mode != plan.Never {
				speed := v.Speed // mesurée, sinon le minimum prévu
				if speed == 0 {
					speed = v.Plan.MinSpeed
				}
				out = append(out, map[string]any{"id": v.ID, "object": "model", "created": v.Added / 1000, "owned_by": "zokas-colosse", "context_length": v.Plan.Context, "supports_tools": v.Info.Tools, "supports_images": v.Images.Status == "pret", "loaded": v.Loaded, "speed": speed})
			}
		}
		reply(w, 200, map[string]any{"object": "list", "data": out})
	})
	for _, p := range []string{"/v1/chat/completions", "/v1/completions", "/v1/responses", "/v1/messages"} {
		mux.HandleFunc("POST "+p, s.proxy)
	}
	return s.guard(mux)
}

// media explique pourquoi un modèle n'a pas sa place parmi les modèles de texte.
var media = map[string]string{
	"video": "C'est un modèle de vidéos, pas un modèle de texte. Les modèles de vidéos se choisissent dans la page Créer, qui propose ceux que cette machine peut faire tourner.",
	"image": "C'est un modèle d'images, pas un modèle de texte. Les modèles d'images se choisissent dans la page Créer, qui propose ceux que cette machine peut faire tourner.",
	"son":   "C'est un modèle de son. COLOSSE ne sait pas encore s'en servir.",
}

var reSize = regexp.MustCompile(`^(\d{3,4})x(\d{3,4})$`)

// images crée des images selon le protocole d'OpenAI. La réponse attend la fin du
// calcul ; si l'application s'en va, le travail est arrêté.
func (s *Server) images(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Model  string `json:"model"`
		Prompt string `json:"prompt"`
		Size   string `json:"size"`
		N      int    `json:"n"`
		Seed   *int64 `json:"seed"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		refuse(w, 400, "Demande illisible.")
		return
	}
	o := Order{Model: in.Model, Prompt: in.Prompt, Count: in.N, Seed: in.Seed, W: 1024, H: 1024}
	if k := s.Art.maker(in.Model); k == nil || k.Kind != "image" {
		refuse(w, 404, "Modèle d'images inconnu : « "+in.Model+" ». Voir la page Créer de COLOSSE.")
		return
	}
	if in.Size != "" && in.Size != "auto" {
		m := reSize.FindStringSubmatch(in.Size)
		if m == nil {
			refuse(w, 400, "Taille attendue : 1024x1024 par exemple.")
			return
		}
		o.W, _ = strconv.Atoi(m[1])
		o.H, _ = strconv.Atoi(m[2])
	}
	ids, err := s.Art.Ask(o)
	if err != nil {
		refuse(w, 400, err.Error())
		return
	}
	out := []map[string]string{}
	for _, id := range ids {
		c, err := s.Art.Wait(r.Context(), id)
		if err == nil && c.Status != "pret" {
			err = errors.New(cmp.Or(c.Error, "Création arrêtée."))
		}
		var p string
		if err == nil {
			p, err = s.Art.File(r.Context(), id, false)
		}
		var b []byte
		if err == nil {
			b, err = os.ReadFile(p)
		}
		if err != nil {
			for _, id := range ids {
				_ = s.Art.Cancel(id)
			}
			if r.Context().Err() == nil {
				refuse(w, 503, err.Error())
			}
			return
		}
		out = append(out, map[string]string{"b64_json": base64.StdEncoding.EncodeToString(b)})
	}
	reply(w, 200, map[string]any{"created": time.Now().Unix(), "data": out})
}

var (
	reRate = regexp.MustCompile(`"predicted_per_second":\s*([0-9.eE+-]+)`)
	reN    = regexp.MustCompile(`"predicted_n":\s*(\d+)`)
)

// hasImage dit si une demande contient une image, dans l'un des protocoles servis.
func hasImage(body []byte) bool {
	type part struct {
		Type    string          `json:"type"`
		Content json.RawMessage `json:"content"`
	}
	var in struct {
		Messages []part          `json:"messages"`
		Input    json.RawMessage `json:"input"`
	}
	if json.Unmarshal(body, &in) != nil {
		return false
	}
	var see func(l []part) bool
	see = func(l []part) bool {
		for _, p := range l {
			switch p.Type {
			case "image_url", "input_image", "image":
				return true
			}
			var sub []part // absent, ou un simple texte : rien à y chercher
			if json.Unmarshal(p.Content, &sub) == nil && see(sub) {
				return true
			}
		}
		return false
	}
	var input []part
	_ = json.Unmarshal(in.Input, &input)
	return see(in.Messages) || see(input)
}

// proxy transmet une demande au moteur, en le chargeant d'abord s'il le faut. Un
// grand modèle met parfois une minute à charger ou à lire un long texte : des
// signes de vie partent pendant ce temps, pour que l'application ne croie pas à
// une panne.
func (s *Server) proxy(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
	if err != nil {
		refuse(w, 413, "Demande trop lourde.")
		return
	}
	var in struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		refuse(w, 400, "Demande illisible.")
		return
	}
	st := s.M.State()
	known := false
	for _, v := range st.Models {
		known = known || v.ID == in.Model
	}
	if !known {
		refuse(w, 404, "Modèle inconnu : « "+in.Model+" ». Voir GET /v1/models.")
		return
	}
	out := &lively{w: w, stream: in.Stream}
	if in.Stream {
		ctx, cancel := context.WithCancel(r.Context())
		defer func() { cancel(); out.wait() }()
		out.beat(ctx, s.Beat)
	}
	p, release, err := s.M.Acquire(r.Context(), in.Model, hasImage(body))
	if err != nil {
		if r.Context().Err() == nil {
			out.fail(503, err.Error())
		}
		return
	}
	defer release()
	q, err := http.NewRequestWithContext(r.Context(), "POST", p.URL+r.URL.Path, bytes.NewReader(body))
	if err != nil {
		out.fail(500, err.Error())
		return
	}
	q.Header.Set("Content-Type", "application/json")
	q.Header.Set("Authorization", "Bearer "+p.Key)
	res, err := direct.Do(q)
	if err != nil {
		if r.Context().Err() == nil {
			out.fail(502, "Le moteur s'est arrêté pendant la réponse. Relancez la demande : il sera rechargé.")
		}
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		out.raw(res.StatusCode, b)
		return
	}
	out.open(res.Header.Get("Content-Type"))
	var end []byte
	buf := make([]byte, 32<<10)
	for {
		n, err := res.Body.Read(buf)
		if n > 0 {
			if out.send(buf[:n]) != nil {
				return
			}
			if end = append(end, buf[:n]...); len(end) > 16<<10 {
				end = append([]byte{}, end[len(end)-8<<10:]...)
			}
		}
		if err == io.EOF && (!in.Stream || complete(end) || !dead(p.Done())) {
			break
		}
		if err != nil {
			if in.Stream && r.Context().Err() == nil {
				out.fail(502, "Le moteur s'est arrêté pendant la réponse.")
			}
			return
		}
	}
	if m, n := reRate.FindSubmatch(end), reN.FindSubmatch(end); m != nil && n != nil {
		if k, _ := strconv.Atoi(string(n[1])); k >= 16 { // trop court pour être parlant
			v, _ := strconv.ParseFloat(string(m[1]), 64)
			s.M.measured(in.Model, v)
		}
	}
}

// complete dit si le flux porte la marque de fin de son protocole.
func complete(end []byte) bool {
	for _, m := range []string{"[DONE]", "response.completed", "message_stop"} {
		if bytes.Contains(end, []byte(m)) {
			return true
		}
	}
	return false
}

func dead(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	case <-time.After(500 * time.Millisecond):
		return false
	}
}

// direct parle au moteur local, sans délai global : une réponse peut durer.
var direct = &http.Client{Transport: &http.Transport{Proxy: nil, DisableCompression: true, MaxIdleConnsPerHost: 4}}

// lively écrit une réponse, et des signes de vie tant que rien n'arrive.
type lively struct {
	w      http.ResponseWriter
	stream bool
	mu     sync.Mutex
	opened bool
	last   time.Time
	edge   bool // entre deux évènements : un commentaire peut s'y glisser
	wg     sync.WaitGroup
}

func (l *lively) beat(ctx context.Context, every time.Duration) {
	l.last, l.edge = time.Now(), true
	l.wg.Go(func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				l.mu.Lock()
				if l.edge && time.Since(l.last) >= every/2 {
					l.head("text/event-stream")
					_, _ = io.WriteString(l.w, ": patience\n\n")
					l.flush()
				}
				l.mu.Unlock()
			}
		}
	})
}
func (l *lively) wait() { l.wg.Wait() }
func (l *lively) head(ct string) {
	if !l.opened {
		l.opened = true
		l.w.Header().Set("Content-Type", ct)
		l.w.Header().Set("Cache-Control", "no-store")
		l.w.WriteHeader(200)
	}
}
func (l *lively) flush() {
	if f, ok := l.w.(http.Flusher); ok {
		f.Flush()
	}
}
func (l *lively) open(ct string) { l.mu.Lock(); l.head(ct); l.mu.Unlock() }
func (l *lively) send(b []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err := l.w.Write(b)
	l.last, l.edge = time.Now(), bytes.HasSuffix(b, []byte("\n\n"))
	l.flush()
	return err
}

func (l *lively) raw(code int, b []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.opened {
		l.opened = true
		l.w.Header().Set("Content-Type", "application/json; charset=utf-8")
		l.w.WriteHeader(code)
		_, _ = l.w.Write(b)
		return
	}
	// La réponse a déjà commencé : l'erreur suit dans le flux.
	_, _ = l.w.Write(append(append([]byte("data: "), bytes.ReplaceAll(bytes.TrimSpace(b), []byte("\n"), nil)...), "\n\n"...))
	l.edge = true
	l.flush()
}

func (l *lively) fail(code int, msg string) {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{"message": msg, "type": "colosse", "code": code}})
	l.raw(code, b)
}
