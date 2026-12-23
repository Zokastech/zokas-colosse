// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

// Package server tient la bibliothèque de modèles, charge celui qu'on demande et
// parle le protocole d'OpenAI.
package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zokastech/zokas-colosse/internal/engine"
	"github.com/zokastech/zokas-colosse/internal/gguf"
	"github.com/zokastech/zokas-colosse/internal/hub"
	"github.com/zokastech/zokas-colosse/internal/hw"
	"github.com/zokastech/zokas-colosse/internal/plan"
)

// Model est un modèle de la bibliothèque, tel qu'enregistré dans son dossier.
type Model struct {
	ID      string      `json:"id"`
	Variant hub.Variant `json:"variant"`
	Info    gguf.Info   `json:"info"`
	Context int         `json:"context"` // 0 : choisi par COLOSSE
	Speed   float64     `json:"speed"`   // mesurée, jetons par seconde
	Want    bool        `json:"want"`    // téléchargement à poursuivre
	Added   int64       `json:"added"`
	// Vision est le complément qui lit les images, une fois demandé.
	Vision     *hub.Variant `json:"vision,omitempty"`
	WantVision bool         `json:"want_vision,omitempty"`
	NoVision   bool         `json:"no_vision,omitempty"` // cherché : ce modèle n'en a pas
}

type job struct {
	cancel context.CancelFunc
	p      *hub.Progress
	err    string
	on     bool
	rate   float64
}

type loaded struct {
	id   string
	sees bool // chargé avec de quoi lire les images
	proc *engine.Proc
	refs int
	last time.Time
	free chan struct{} // reçoit un signal quand refs retombe à zéro
}

type Manager struct {
	Dir, Models string
	Hub         *hub.Client
	Inst        *engine.Installer
	Idle        time.Duration
	Log         *slog.Logger

	ctx   context.Context
	stop  context.CancelFunc
	mu    sync.Mutex
	list  map[string]*Model
	jobs  map[string]*job
	cache map[string]gguf.Info
	speed float64
	cur   *loaded
	say   string // ce que fait le moteur
	fail  string
	log   []string      // journal du dernier moteur en échec
	gate  chan struct{} // un seul changement de modèle à la fois
	pull  chan struct{} // un seul téléchargement à la fois
	wg    sync.WaitGroup
}

func NewManager(dir, models string, log *slog.Logger) (*Manager, error) {
	for _, d := range []string{dir, models} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	m := &Manager{Dir: dir, Models: models, Hub: hub.New(), Inst: engine.NewInstaller(filepath.Join(dir, "moteur")), Idle: 15 * time.Minute, Log: log,
		list: map[string]*Model{}, jobs: map[string]*job{}, cache: map[string]gguf.Info{}, gate: make(chan struct{}, 1), pull: make(chan struct{}, 1)}
	m.ctx, m.stop = context.WithCancel(context.Background())
	var st struct {
		Speed float64              `json:"disk_speed"`
		Cache map[string]gguf.Info `json:"cache"`
	}
	if b, err := os.ReadFile(filepath.Join(dir, "etat.json")); err == nil && json.Unmarshal(b, &st) == nil {
		m.speed = st.Speed
		if st.Cache != nil {
			m.cache = st.Cache
		}
	}
	left, _ := filepath.Glob(filepath.Join(models, "mesure-*.tmp")) // mesure interrompue par un arrêt brutal
	for _, f := range left {
		_ = os.Remove(f)
	}
	es, err := os.ReadDir(models)
	if err != nil {
		return nil, err
	}
	for _, e := range es {
		b, err := os.ReadFile(filepath.Join(models, e.Name(), "colosse.json"))
		if err != nil {
			continue
		}
		var x Model
		if json.Unmarshal(b, &x) == nil && x.ID == e.Name() {
			m.list[x.ID] = &x
		}
	}
	return m, nil
}

// Start reprend les téléchargements interrompus et surveille l'inactivité.
func (m *Manager) Start() {
	m.mu.Lock()
	for id, x := range m.list {
		if x.Want {
			m.launch(id)
		}
		if x.WantVision {
			m.launchVision(id)
		}
	}
	slow := m.speed == 0
	m.mu.Unlock()
	if slow {
		m.wg.Go(func() { _, _ = m.Measure(m.ctx) })
	}
	m.wg.Go(func() {
		t := time.NewTicker(min(m.Idle/4+time.Millisecond, 30*time.Second))
		defer t.Stop()
		for {
			select {
			case <-m.ctx.Done():
				return
			case <-t.C:
				m.rest()
			}
		}
	})
}

func (m *Manager) Close() {
	m.stop()
	m.mu.Lock()
	c := m.cur
	m.cur = nil
	m.mu.Unlock()
	if c != nil {
		c.proc.Stop()
	}
	m.wg.Wait()
}

func (m *Manager) dir(id string) string { return filepath.Join(m.Models, id) }

func (m *Manager) save(x *Model) error {
	if err := os.MkdirAll(m.dir(x.ID), 0o755); err != nil {
		return err
	}
	return hub.WriteJSON(filepath.Join(m.dir(x.ID), "colosse.json"), x)
}

func (m *Manager) saveState() {
	_ = hub.WriteJSON(filepath.Join(m.Dir, "etat.json"), map[string]any{"disk_speed": m.speed, "cache": m.cache})
}

func (m *Manager) Machine() hw.Machine {
	h := hw.Detect(m.Models)
	m.mu.Lock()
	h.DiskSpeed = m.speed
	m.mu.Unlock()
	return h
}

// Measure mesure le disque, sur le plus gros modèle présent s'il y en a un.
func (m *Manager) Measure(ctx context.Context) (float64, error) {
	big, size := "", int64(0)
	m.mu.Lock()
	for id, x := range m.list {
		for _, f := range x.Variant.Files {
			p := filepath.Join(m.dir(id), path.Base(f.Path))
			if st, err := os.Stat(p); err == nil && st.Size() > size {
				big, size = p, st.Size()
			}
		}
	}
	m.mu.Unlock()
	if big == "" && hw.Free(m.Models) < 2<<30 {
		return 0, errors.New("Disque trop plein pour mesurer sa vitesse.")
	}
	v, err := hw.DiskSpeed(ctx, big, m.Models)
	if err != nil {
		return 0, err
	}
	m.mu.Lock()
	m.speed = v
	m.saveState()
	m.mu.Unlock()
	return v, nil
}

// ---- Choisir ----

type Offer struct {
	hub.Variant
	ID   string     `json:"id"`
	Info *gguf.Info `json:"info"`
	Plan *plan.Plan `json:"plan"`
	Here bool       `json:"here"`
}

func key(v hub.Variant) string { return v.Repo + "@" + v.Commit + ":" + v.Quant }

func (m *Manager) inspect(ctx context.Context, v hub.Variant) (gguf.Info, error) {
	m.mu.Lock()
	in, ok := m.cache[key(v)]
	m.mu.Unlock()
	if ok {
		return in, nil
	}
	in, err := m.Hub.Inspect(ctx, v)
	if err != nil {
		return in, err
	}
	m.mu.Lock()
	if len(m.cache) > 200 {
		clear(m.cache)
	}
	m.cache[key(v)] = in
	m.saveState()
	m.mu.Unlock()
	return in, nil
}

func (m *Manager) offer(ctx context.Context, v hub.Variant, h hw.Machine) (Offer, error) {
	o := Offer{Variant: v, ID: v.ID()}
	in, err := m.inspect(ctx, v)
	if err != nil {
		return o, err
	}
	p := plan.Make(in, h, hub.Have(m.dir(o.ID), v), 0)
	m.mu.Lock()
	_, o.Here = m.list[o.ID]
	m.mu.Unlock()
	o.Info, o.Plan = &in, &p
	return o, nil
}

// Preference classe les compressions : quatre bits d'abord, bon équilibre ; en
// dessous de trois bits, les réponses se dégradent nettement.
var Preference = []*regexp.Regexp{
	regexp.MustCompile(`^(UD-)?Q4_K_(M|XL)$|^MXFP4`), regexp.MustCompile(`^(UD-)?I?Q4`), regexp.MustCompile(`^(UD-)?I?Q3`), regexp.MustCompile(`^(UD-)?Q2_K`),
}

const minSpeed = 1.5

// Recommend cherche, du plus capable au plus léger, le premier modèle qui tournera
// à une vitesse utilisable avec la place disponible.
func (m *Manager) Recommend(ctx context.Context) (Offer, error) {
	h := m.Machine()
	var last error
	for _, c := range Catalogue {
		vs, err := m.Hub.Variants(ctx, c.Repo)
		if err != nil {
			last = err
			continue
		}
		for _, re := range Preference {
			i := slices.IndexFunc(vs, func(v hub.Variant) bool { return re.MatchString(v.Quant) })
			if i < 0 || vs[i].Size+plan.Reserve > h.DiskFree+hub.Have(m.dir(vs[i].ID()), vs[i]) {
				continue
			}
			o, err := m.offer(ctx, vs[i], h)
			if err != nil {
				last = err
				continue
			}
			if o.Plan.DiskOK && (o.Plan.Mode == plan.Memory || o.Plan.Mode == plan.Stream && (h.DiskSpeed == 0 || o.Plan.MinSpeed >= minSpeed)) {
				return o, nil
			}
		}
	}
	if last != nil {
		return Offer{}, last
	}
	return Offer{}, errors.New("Aucun modèle du catalogue ne convient : libérez de la place sur le disque.")
}

// ---- Télécharger ----

func (m *Manager) Add(ctx context.Context, repo, quant string) (string, error) {
	vs, err := m.Hub.Variants(ctx, repo)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(vs, func(v hub.Variant) bool { return strings.EqualFold(v.Quant, quant) })
	if i < 0 {
		return "", fmt.Errorf("Version %s introuvable dans %s.", quant, repo)
	}
	v := vs[i]
	id := v.ID()
	m.mu.Lock()
	old := m.list[id]
	m.mu.Unlock()
	if old != nil {
		// Le modèle garde la version figée au premier téléchargement.
		return id, m.Resume(id)
	}
	in, err := m.inspect(ctx, v)
	if err != nil {
		return "", err
	}
	p := plan.Make(in, m.Machine(), 0, 0)
	if !p.DiskOK || p.Mode == plan.Never {
		return "", errors.New(p.Text)
	}
	x := &Model{ID: id, Variant: v, Info: in, Want: true, Added: time.Now().UnixMilli()}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.save(x); err != nil {
		return "", err
	}
	m.list[id] = x
	m.launch(id)
	return id, nil
}

func (m *Manager) Resume(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	x := m.list[id]
	if x == nil {
		return errMissing
	}
	x.Want = true
	m.launch(id)
	return m.save(x)
}

func (m *Manager) Pause(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	x := m.list[id]
	if x == nil {
		return errMissing
	}
	x.Want = false
	if j := m.jobs[id]; j != nil {
		j.cancel()
	}
	return m.save(x)
}

// eyes est le nom du téléchargement du complément d'images d'un modèle.
func eyes(id string) string { return id + "/images" }

var errBlind = errors.New("Ce modèle ne sait pas lire les images. Choisissez-en un autre, par exemple Qwen4 35B.")

// FindVision cherche le complément qui permet au modèle de lire les images, et le
// télécharge si get est vrai. Sa taille est ainsi connue avant d'accepter.
func (m *Manager) FindVision(ctx context.Context, id string, get bool) error {
	m.mu.Lock()
	x := m.list[id]
	if x == nil {
		m.mu.Unlock()
		return errMissing
	}
	v, repo := x.Vision, x.Variant.Repo
	m.mu.Unlock()
	if v == nil {
		var err error
		if v, err = m.Hub.Vision(ctx, repo); err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if x = m.list[id]; x == nil {
		return errMissing
	}
	x.Vision, x.NoVision = v, v == nil
	if get = get && v != nil; get {
		x.WantVision = true
		m.launchVision(id)
	}
	return m.save(x)
}

// StopVision arrête ce téléchargement ; ce qui est reçu est gardé.
func (m *Manager) StopVision(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	x := m.list[id]
	if x == nil {
		return errMissing
	}
	x.WantVision = false
	if j := m.jobs[eyes(id)]; j != nil {
		j.cancel()
	}
	return m.save(x)
}

// sees suppose le verrou pris.
func (m *Manager) sees(id string) bool {
	x := m.list[id]
	return x != nil && x.Vision != nil && m.whole(id, *x.Vision)
}

var errMissing = errors.New("Modèle inconnu.")

// launch suppose le verrou pris.
func (m *Manager) launch(id string) {
	if !m.ready(id) {
		m.fetch(id, id, m.list[id].Variant, func(x *Model) { x.Want = false })
	}
}

// launchVision suppose le verrou pris.
func (m *Manager) launchVision(id string) {
	if x := m.list[id]; x.Vision != nil && !m.sees(id) {
		m.fetch(eyes(id), id, *x.Vision, func(x *Model) { x.WantVision = false })
	}
}

// fetch télécharge v dans le dossier du modèle, et appelle done une fois complet.
func (m *Manager) fetch(name, id string, v hub.Variant, done func(*Model)) {
	if j := m.jobs[name]; j != nil && j.on {
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	j := &job{cancel: cancel, p: &hub.Progress{}, on: true}
	j.p.Total = v.Size
	j.p.Done.Store(hub.Have(m.dir(id), v))
	j.p.Phase.Store("attente")
	m.jobs[name] = j
	m.wg.Go(func() {
		defer cancel()
		var err error
		select {
		case m.pull <- struct{}{}:
			go m.meter(ctx, j)
			err = m.Hub.Download(ctx, v, m.dir(id), j.p)
			<-m.pull
		case <-ctx.Done():
			err = ctx.Err()
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		j.on = false
		x := m.list[id]
		if x == nil {
			return
		}
		if err == nil {
			done(x)
			_ = m.save(x)
			m.Log.Info("téléchargement terminé", "modele", name)
		} else if ctx.Err() == nil {
			j.err = err.Error()
			m.Log.Warn("téléchargement interrompu", "modele", name, "erreur", err)
		}
	})
}

// meter lisse le débit affiché.
func (m *Manager) meter(ctx context.Context, j *job) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	last := j.p.Done.Load()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n := j.p.Done.Load()
			m.mu.Lock()
			j.rate = j.rate*0.8 + float64(max(n-last, 0))*0.2
			m.mu.Unlock()
			last = n
		}
	}
}

// ready suppose le verrou pris.
func (m *Manager) ready(id string) bool {
	x := m.list[id]
	return x != nil && m.whole(id, x.Variant)
}

func (m *Manager) whole(id string, v hub.Variant) bool {
	for _, f := range v.Files {
		st, err := os.Stat(filepath.Join(m.dir(id), path.Base(f.Path)))
		if err != nil || st.Size() != f.Size {
			return false
		}
	}
	return true
}

func (m *Manager) Remove(ctx context.Context, id string) error {
	m.mu.Lock()
	if m.list[id] == nil {
		m.mu.Unlock()
		return errMissing
	}
	js := []*job{}
	for _, n := range []string{id, eyes(id)} {
		if j := m.jobs[n]; j != nil {
			j.cancel()
			js = append(js, j)
		}
	}
	m.mu.Unlock()
	if err := m.Unload(ctx, id); err != nil {
		return err
	}
	for range 200 { // le téléchargement lâche ses fichiers
		m.mu.Lock()
		on := slices.ContainsFunc(js, func(j *job) bool { return j.on })
		m.mu.Unlock()
		if !on {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Seuls les fichiers que COLOSSE a créés sont effacés.
	files := slices.Clone(m.list[id].Variant.Files)
	if v := m.list[id].Vision; v != nil {
		files = append(files, v.Files...)
	}
	for _, f := range files {
		p := filepath.Join(m.dir(id), path.Base(f.Path))
		for _, s := range []string{"", ".part", ".etat", ".etat.tmp"} {
			_ = os.Remove(p + s)
		}
	}
	_ = os.Remove(filepath.Join(m.dir(id), "colosse.json"))
	_ = os.Remove(m.dir(id))
	delete(m.list, id)
	delete(m.jobs, id)
	delete(m.jobs, eyes(id))
	m.fail = ""
	return nil
}

func (m *Manager) SetContext(id string, n int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	x := m.list[id]
	if x == nil {
		return errMissing
	}
	if n != 0 && (n < 1024 || x.Info.Context > 0 && n > x.Info.Context) {
		return fmt.Errorf("Le contexte va de 1 024 à %d jetons.", x.Info.Context)
	}
	x.Context = n
	return m.save(x)
}

// ---- Charger ----

func (m *Manager) note(s string) { m.mu.Lock(); m.say = s; m.mu.Unlock() }

// Acquire charge le modèle si besoin et le réserve. release est à appeler une fois.
// Un modèle en train de répondre n'est jamais coupé pour en charger un autre.
//
// images : la demande en contient. Le complément qui les lit occupe de la mémoire,
// il n'est donc chargé qu'à la première image ; il reste ensuite avec le modèle.
func (m *Manager) Acquire(ctx context.Context, id string, images bool) (*engine.Proc, func(), error) {
	select {
	case m.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	defer func() { <-m.gate }()
	m.mu.Lock()
	x, ok := m.list[id], m.ready(id)
	if x == nil || !ok {
		m.mu.Unlock()
		if x == nil {
			return nil, nil, errMissing
		}
		return nil, nil, errors.New("Ce modèle n'est pas encore téléchargé en entier.")
	}
	if images && !m.sees(id) {
		none := x.NoVision
		m.mu.Unlock()
		if none {
			return nil, nil, errBlind
		}
		return nil, nil, errors.New("Pour lire les images, ce modèle a besoin d'un complément. Ajoutez-le dans COLOSSE, page Modèles, bouton « Lire les images ».")
	}
	mod := *x
	if c := m.cur; c != nil && c.id == id && alive(c.proc) && (c.sees || !images) {
		defer m.mu.Unlock()
		return c.proc, m.hold(c), nil
	}
	m.mu.Unlock()
	return m.swap(ctx, id, images, func() (*engine.Proc, error) { return m.load(mod, images) })
}

// swap remplace ce qui occupe la mémoire par un autre moteur, et le réserve. La
// porte est tenue.
func (m *Manager) swap(ctx context.Context, id string, sees bool, load func() (*engine.Proc, error)) (*engine.Proc, func(), error) {
	if err := m.drop(ctx); err != nil {
		return nil, nil, err
	}
	defer m.note("")
	m.mu.Lock()
	m.fail = ""
	m.mu.Unlock()
	p, err := load()
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		if m.fail = err.Error(); p != nil {
			m.log = p.Log()
		}
		return nil, nil, err
	}
	if m.ctx.Err() != nil {
		go p.Stop()
		return nil, nil, m.ctx.Err()
	}
	m.cur = &loaded{id: id, sees: sees, proc: p, free: make(chan struct{}, 1), last: time.Now()}
	return p, m.hold(m.cur), nil
}

func (m *Manager) load(x Model, images bool) (*engine.Proc, error) {
	bin, _ := m.Inst.Path()
	if bin == "" {
		m.note("Installation du moteur")
		if err := m.Inst.Install(m.ctx, m.note); err != nil {
			return nil, err
		}
		bin, _ = m.Inst.Path()
	}
	pl := plan.Make(x.Info, m.Machine(), x.Info.Total, x.Context)
	if pl.Mode == plan.Never {
		return nil, errors.New(pl.Text)
	}
	m.Log.Info("chargement", "modele", x.ID, "mode", pl.Mode, "contexte", pl.Context)
	vision := ""
	if images {
		vision = filepath.Join(m.dir(x.ID), path.Base(x.Vision.Files[0].Path))
	}
	return engine.Start(m.ctx, bin, filepath.Join(m.dir(x.ID), path.Base(x.Variant.Files[0].Path)), vision, x.ID, pl, m.note)
}

func alive(p *engine.Proc) bool {
	select {
	case <-p.Done():
		return false
	default:
		return true
	}
}

// hold suppose le verrou pris.
func (m *Manager) hold(c *loaded) func() {
	c.refs++
	return sync.OnceFunc(func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		c.last = time.Now()
		if c.refs--; c.refs == 0 {
			select {
			case c.free <- struct{}{}:
			default:
			}
		}
	})
}

// drop arrête le modèle chargé, une fois ses réponses finies. La porte est tenue.
func (m *Manager) drop(ctx context.Context) error {
	for {
		m.mu.Lock()
		c := m.cur
		if c == nil {
			m.mu.Unlock()
			return nil
		}
		if c.refs == 0 || !alive(c.proc) {
			m.cur = nil
			m.mu.Unlock()
			c.proc.Stop()
			return nil
		}
		m.mu.Unlock()
		if strings.HasPrefix(c.id, studioID) {
			m.note("Attente de la fin de la création en cours")
		} else {
			m.note("Attente de la fin de la réponse en cours")
		}
		select {
		case <-c.free:
		case <-c.proc.Done():
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Unload libère la mémoire. id vide : quel que soit le modèle.
func (m *Manager) Unload(ctx context.Context, id string) error {
	select {
	case m.gate <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-m.gate; m.note("") }()
	m.mu.Lock()
	other := m.cur == nil || id != "" && m.cur.id != id
	m.mu.Unlock()
	if other {
		return nil
	}
	return m.drop(ctx)
}

func (m *Manager) rest() {
	select {
	case m.gate <- struct{}{}:
	default:
		return
	}
	defer func() { <-m.gate }()
	m.mu.Lock()
	idle := m.cur != nil && m.cur.refs == 0 && time.Since(m.cur.last) > m.Idle
	m.mu.Unlock()
	if idle {
		m.Log.Info("modèle au repos, mémoire libérée")
		_ = m.drop(m.ctx)
	}
}

func (m *Manager) measured(id string, v float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if x := m.list[id]; x != nil && v > 0 && v < 1e5 {
		if x.Speed == 0 {
			x.Speed = v
		} else {
			x.Speed = x.Speed*0.6 + v*0.4
		}
		_ = m.save(x)
	}
}

// ---- Décrire ----

type View struct {
	Model
	Plan   plan.Plan `json:"plan"`
	Status string    `json:"status"` // pret, telechargement, attente, verification, pause, erreur
	Done   int64     `json:"done"`
	Rate   float64   `json:"rate"`
	Error  string    `json:"error"`
	Loaded bool      `json:"loaded"`
	Busy   bool      `json:"busy"`
	Images Images    `json:"images"`
}

// Images dit si le modèle peut lire les images.
type Images struct {
	Status string `json:"status"` // pret, telechargement, attente, verification, pause, erreur, absent ; vide : pas encore cherché
	Done   int64  `json:"done"`
	Size   int64  `json:"size"`
	Error  string `json:"error"`
}

// images suppose le verrou pris.
func (m *Manager) images(id string) (i Images) {
	x := m.list[id]
	if x.Vision == nil {
		if x.NoVision {
			i.Status = "absent"
		}
		return i
	}
	i.Size = x.Vision.Size
	if m.sees(id) {
		i.Status, i.Done = "pret", i.Size
		return i
	}
	i.Status, i.Done = "pause", hub.Have(m.dir(id), *x.Vision)
	if j := m.jobs[eyes(id)]; j != nil && j.on {
		i.Status, _ = j.p.Phase.Load().(string)
		i.Done = j.p.Done.Load()
	} else if j != nil && j.err != "" {
		i.Status, i.Error = "erreur", j.err
	}
	return i
}

type State struct {
	Version string     `json:"version"`
	Machine hw.Machine `json:"machine"`
	Budget  int64      `json:"budget"`
	Engine  int        `json:"engine"` // version du moteur, 0 : à installer
	Own     bool       `json:"own"`    // moteur fourni par la personne
	Say     string     `json:"say"`
	Fail    string     `json:"fail"`
	Models  []View     `json:"models"`
	Dir     string     `json:"dir"`
}

func (m *Manager) State() State {
	h := m.Machine()
	bin, b := m.Inst.Path()
	m.mu.Lock()
	defer m.mu.Unlock()
	s := State{Version: Version, Machine: h, Budget: plan.Budget(h), Engine: b, Own: bin != "" && b == 0, Say: m.say, Fail: m.fail, Models: []View{}, Dir: m.Models}
	for id, x := range m.list {
		have := hub.Have(m.dir(id), x.Variant)
		v := View{Model: *x, Status: "pause", Done: have, Images: m.images(id), Plan: plan.Make(x.Info, h, have, x.Context)}
		if m.ready(id) {
			v.Status = "pret"
		} else if j := m.jobs[id]; j != nil {
			if j.on {
				v.Status, _ = j.p.Phase.Load().(string)
				v.Done, v.Rate = j.p.Done.Load(), j.rate
			} else if j.err != "" {
				v.Status, v.Error = "erreur", j.err
			}
		}
		if c := m.cur; c != nil && c.id == id && alive(c.proc) {
			v.Loaded, v.Busy = true, c.refs > 0
		}
		s.Models = append(s.Models, v)
	}
	slices.SortFunc(s.Models, func(a, b View) int { return cmp.Compare(a.Added, b.Added) })
	return s
}

func (m *Manager) EngineLog() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur == nil {
		return append([]string{}, m.log...)
	}
	return m.cur.proc.Log()
}
