// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zokastech/zokas-colosse/internal/engine"
	"github.com/zokastech/zokas-colosse/internal/hub"
	"github.com/zokastech/zokas-colosse/internal/hw"
	"github.com/zokastech/zokas-colosse/internal/plan"
)

// studioID précède le nom d'un modèle de création quand il occupe la mémoire.
const studioID = "creation:"

// Creation est une image ou une vidéo, demandée ou terminée.
type Creation struct {
	ID       string  `json:"id"`
	Kind     string  `json:"kind"`
	Model    string  `json:"model"`
	Prompt   string  `json:"prompt"`
	From     string  `json:"from,omitempty"` // création de départ
	W        int     `json:"w"`
	H        int     `json:"h"`
	Seconds  int     `json:"seconds,omitempty"`
	Seed     int64   `json:"seed"`
	Status   string  `json:"status"` // attente, en_cours, pret, erreur, arrete
	Stage    string  `json:"stage,omitempty"`
	Step     int     `json:"step,omitempty"`
	Steps    int     `json:"steps,omitempty"`
	Error    string  `json:"error,omitempty"`
	Added    int64   `json:"added"`
	Started  int64   `json:"started,omitempty"`
	Took     float64 `json:"took,omitempty"` // secondes
	Guess    float64 `json:"guess,omitempty"`
	cancel   context.CancelFunc
	finished chan struct{}
}

type studioState struct {
	Parts map[string]hub.Variant `json:"parts"` // par dépôt et fichier : version figée
	Sets  map[string][]File      `json:"sets"`  // fichiers retenus pour chaque modèle ajouté
	Want  map[string]bool        `json:"want"`
	// Rate est la durée mesurée, en secondes par million de points et par image.
	Rate map[string]float64 `json:"rate"`
	// Safe : la puce graphique a rendu une image vide ; le décodage passe par le processeur.
	Safe map[string]bool `json:"safe"`
}

// Studio crée des images et des vidéos. Il partage la mémoire avec les modèles de
// texte : un seul moteur tourne à la fois.
type Studio struct {
	Inst   *engine.Installer
	Makers []Maker
	m      *Manager
	dir    string // fichiers des modèles
	out    string // créations
	st     studioState
	items  map[string]*Creation
	wake   chan struct{}
	conv   sync.Mutex
}

// NewStudio relit ce qui a été téléchargé et créé.
func NewStudio(m *Manager) (*Studio, error) {
	dec := full
	if runtime.GOOS == "darwin" {
		dec = tiny
	}
	s := &Studio{Inst: engine.NewStudioInstaller(filepath.Join(m.Dir, "moteur-images")), Makers: Makers(dec), m: m,
		dir: filepath.Join(m.Models, "creation"), out: filepath.Join(m.Dir, "creations"), items: map[string]*Creation{}, wake: make(chan struct{}, 1)}
	for _, d := range []string{s.dir, s.out} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	if b, err := os.ReadFile(filepath.Join(s.dir, "etat.json")); err == nil {
		_ = json.Unmarshal(b, &s.st)
	}
	for _, p := range []any{&s.st.Parts, &s.st.Sets, &s.st.Want, &s.st.Rate, &s.st.Safe} {
		switch p := p.(type) {
		case *map[string]hub.Variant:
			if *p == nil {
				*p = map[string]hub.Variant{}
			}
		case *map[string][]File:
			if *p == nil {
				*p = map[string][]File{}
			}
		case *map[string]bool:
			if *p == nil {
				*p = map[string]bool{}
			}
		case *map[string]float64:
			if *p == nil {
				*p = map[string]float64{}
			}
		}
	}
	l, _ := filepath.Glob(filepath.Join(s.out, "*.json"))
	for _, f := range l {
		var c Creation
		b, err := os.ReadFile(f)
		if err != nil || json.Unmarshal(b, &c) != nil || c.ID+".json" != filepath.Base(f) || !reCreation.MatchString(c.ID) {
			continue
		}
		if c.Status == "attente" || c.Status == "en_cours" {
			c.Status, c.Error = "arrete", "COLOSSE a été arrêté avant la fin."
		}
		c.finished = make(chan struct{})
		close(c.finished)
		s.items[c.ID] = &c
	}
	return s, nil
}

var reCreation = regexp.MustCompile(`^[0-9a-z]{8,32}$`)

// Start reprend les téléchargements et traite la file des créations.
func (s *Studio) Start() {
	s.m.mu.Lock()
	for id, w := range s.st.Want {
		if w && s.maker(id) != nil {
			s.launch(id)
		}
	}
	s.m.mu.Unlock()
	s.m.wg.Go(func() {
		for {
			c := s.next()
			if c == nil {
				select {
				case <-s.m.ctx.Done():
					return
				case <-s.wake:
				}
				continue
			}
			s.do(c)
			if s.m.ctx.Err() != nil {
				return
			}
		}
	})
}

func (s *Studio) maker(id string) *Maker {
	if i := slices.IndexFunc(s.Makers, func(k Maker) bool { return k.ID == id }); i >= 0 {
		return &s.Makers[i]
	}
	return nil
}

func (f File) key() string { return f.Repo + "/" + f.Path }

// home est le dossier d'une partie : les modèles qui la partagent la retrouvent.
func (s *Studio) home(f File) string {
	return filepath.Join(s.dir, hub.Slug(f.Repo, strings.TrimPrefix(path.Dir(f.Path), "."))) // deux dossiers d'un dépôt peuvent avoir des fichiers du même nom
}
func (s *Studio) file(f File) string { return filepath.Join(s.home(f), path.Base(f.Path)) }

// save suppose le verrou pris.
func (s *Studio) save() error { return hub.WriteJSON(filepath.Join(s.dir, "etat.json"), s.st) }

// have compte ce qui est déjà là. Verrou pris.
func (s *Studio) have(l []File) (n int64) {
	for _, f := range l {
		if v, ok := s.st.Parts[f.key()]; ok {
			n += hub.Have(s.home(f), v)
		}
	}
	return n
}

// whole suppose le verrou pris.
func (s *Studio) whole(l []File) bool {
	for _, f := range l {
		v, ok := s.st.Parts[f.key()]
		if !ok {
			return false
		}
		if st, err := os.Stat(s.file(f)); err != nil || st.Size() != v.Size {
			return false
		}
	}
	return len(l) > 0
}

func total(l []File) (n int64) {
	for _, f := range l {
		n += f.Size
	}
	return n
}

// Fit dit comment un modèle tient sur la machine.
type Fit struct {
	Need int64 // mémoire occupée au plus fort du calcul
	// Disk : le modèle dépasse la mémoire, le disque en prend la suite. Il est
	// découpé en tranches, relues à chaque étape.
	Disk bool
	Read int64 // octets relus sur le disque pour une création
	OK   bool
}

// slices est la mémoire laissée aux tranches d'un modèle lu sur le disque. Une
// tranche pèse quelques centaines de Mo ; en garder plusieurs évite des relectures.
const slicesMin = 2 * gib

// fits prévoit la place d'un jeu de fichiers. Les parties passent l'une après
// l'autre : seule la plus grosse compte. Contrairement à un modèle de texte, relu à
// chaque mot, un modèle d'images ou de vidéos n'est parcouru qu'une fois par étape :
// quelques lectures suffisent pour toute une vidéo.
func fits(k *Maker, l []File, h hw.Machine) (f Fit) {
	budget := plan.Budget(h)
	var side, core, extra int64
	for _, x := range l {
		switch {
		case x.core():
			core = max(core, x.Size)
		case x.Flag == boost || x.Flag == boostHigh:
			extra = max(extra, x.Size)
		default:
			side = max(side, x.Size)
		}
	}
	f.Need = max(side, core+extra) + k.Work
	if f.OK = f.Need <= budget; f.OK {
		return f
	}
	f.Disk, f.Need = true, budget
	f.OK = max(side, slicesMin+extra)+k.Work <= budget && (h.Unified || h.VRAM > 0) // sur le processeur seul, le moteur ne découpe pas
	for _, x := range l {
		n := k.Steps
		if x.Flag == "--high-noise-diffusion-model" {
			n = k.High
		}
		if x.core() {
			f.Read += x.Size * int64(n)
		}
	}
	return f
}

// choose prend le jeu de fichiers le plus fin qui laisse de l'air à la machine,
// sinon le plus léger.
func (s *Studio) choose(k *Maker, h hw.Machine) ([]File, Fit) {
	for _, l := range k.Files {
		if f := fits(k, l, h); !f.Disk && f.Need <= plan.Budget(h)*7/10 {
			return l, f
		}
	}
	l := k.Files[len(k.Files)-1]
	return l, fits(k, l, h)
}

// ---- Modèles ----

// Add télécharge un modèle, ou reprend son téléchargement.
func (s *Studio) Add(id string) error {
	k := s.maker(id)
	if k == nil {
		return errMissing
	}
	h := s.m.Machine()
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	l := s.st.Sets[id]
	if l == nil {
		var f Fit
		if l, f = s.choose(k, h); !f.OK {
			return fmt.Errorf("%s ne tient pas sur cette machine, même avec l'aide du disque : %s de mémoire y sont disponibles pour un modèle.", k.Name, plan.GB(plan.Budget(h)))
		}
		if need := total(l) - s.have(l) + plan.Reserve; h.DiskFree < need {
			return fmt.Errorf("Libérez encore %s sur le disque : %s à télécharger, et %s toujours gardés libres.", plan.GB(need-h.DiskFree), plan.GB(total(l)-s.have(l)), plan.GB(plan.Reserve))
		}
		s.st.Sets[id] = l
	}
	s.st.Want[id] = true
	s.launch(id)
	return s.save()
}

func (s *Studio) Pause(id string) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if s.st.Sets[id] == nil {
		return errMissing
	}
	delete(s.st.Want, id)
	if j := s.m.jobs[studioID+id]; j != nil {
		j.cancel()
	}
	return s.save()
}

// launch suppose le verrou pris.
func (s *Studio) launch(id string) {
	l := s.st.Sets[id]
	if j := s.m.jobs[studioID+id]; l == nil || j != nil && j.on || s.whole(l) {
		return
	}
	ctx, cancel := context.WithCancel(s.m.ctx)
	j := &job{cancel: cancel, p: &hub.Progress{}, on: true}
	j.p.Phase.Store("attente")
	s.m.jobs[studioID+id] = j
	s.m.wg.Go(func() {
		defer cancel()
		err := s.pull(ctx, j, l)
		s.m.mu.Lock()
		defer s.m.mu.Unlock()
		if j.on = false; err == nil {
			delete(s.st.Want, id)
			_ = s.save()
			s.m.Log.Info("téléchargement terminé", "modele", id)
		} else if ctx.Err() == nil {
			j.err = err.Error()
			s.m.Log.Warn("téléchargement interrompu", "modele", id, "erreur", err)
		}
	})
}

func (s *Studio) pull(ctx context.Context, j *job, l []File) error {
	select {
	case s.m.pull <- struct{}{}:
		defer func() { <-s.m.pull }()
	case <-ctx.Done():
		return ctx.Err()
	}
	for _, f := range l {
		s.m.mu.Lock()
		v, ok := s.st.Parts[f.key()]
		s.m.mu.Unlock()
		if !ok {
			var err error
			if v, err = s.m.Hub.Pick(ctx, f.Repo, f.Path); err != nil {
				return err
			}
			s.m.mu.Lock()
			s.st.Parts[f.key()] = v // le même code redonnera les mêmes octets
			err = s.save()
			s.m.mu.Unlock()
			if err != nil {
				return err
			}
		}
		p := &hub.Progress{}
		p.Phase.Store("telechargement")
		s.m.mu.Lock()
		j.p = p
		s.m.mu.Unlock()
		c, stop := context.WithCancel(ctx)
		go s.m.meter(c, j)
		err := s.m.Hub.Download(ctx, v, s.home(f), p)
		stop()
		if err != nil {
			return err
		}
	}
	return nil
}

// Remove efface un modèle, sauf les parties dont un autre se sert encore.
func (s *Studio) Remove(ctx context.Context, id string) error {
	s.m.mu.Lock()
	l := s.st.Sets[id]
	if l == nil {
		s.m.mu.Unlock()
		return errMissing
	}
	for _, c := range s.items {
		if c.Model == id && (c.Status == "attente" || c.Status == "en_cours") {
			s.m.mu.Unlock()
			return errors.New("Ce modèle a encore des créations en cours. Arrêtez-les d'abord.")
		}
	}
	j := s.m.jobs[studioID+id]
	if j != nil {
		j.cancel()
	}
	s.m.mu.Unlock()
	if err := s.m.Unload(ctx, studioID+id); err != nil {
		return err
	}
	for range 200 { // le téléchargement lâche ses fichiers
		s.m.mu.Lock()
		on := j != nil && j.on
		s.m.mu.Unlock()
		if !on {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	delete(s.st.Sets, id)
	delete(s.st.Want, id)
	delete(s.st.Safe, id)
	delete(s.m.jobs, studioID+id)
	for _, f := range l {
		if slices.ContainsFunc(s.sets(), func(o File) bool { return o.key() == f.key() }) {
			continue
		}
		for _, x := range []string{"", ".part", ".etat", ".etat.tmp"} {
			_ = os.Remove(s.file(f) + x)
		}
		_ = os.Remove(s.home(f)) // seulement s'il est vide
		delete(s.st.Parts, f.key())
	}
	return s.save()
}

func (s *Studio) sets() (out []File) {
	for _, l := range s.st.Sets {
		out = append(out, l...)
	}
	return out
}

// ---- Créer ----

// Order est une demande de création.
type Order struct {
	Model   string `json:"model"`
	Prompt  string `json:"prompt"`
	From    string `json:"from"`
	W       int    `json:"w"`
	H       int    `json:"h"`
	Seconds int    `json:"seconds"`
	Seed    *int64 `json:"seed"`
	Count   int    `json:"count"`
}

const maxQueue = 40

// Ask met des créations dans la file.
//
// Une création part d'un texte, ou d'une image faite ici. Les photos venues
// d'ailleurs sont refusées : un modèle local n'a aucun filtre, et rien ne permet de
// savoir si une personne photographiée est d'accord.
func (s *Studio) Ask(o Order) ([]string, error) {
	k := s.maker(o.Model)
	if k == nil {
		return nil, errMissing
	}
	o.Prompt = strings.TrimSpace(o.Prompt)
	if o.Prompt == "" {
		return nil, errors.New("Décrivez ce que vous voulez voir.")
	}
	if len(o.Prompt) > 8000 {
		return nil, errors.New("Description trop longue : 8 000 caractères au plus.")
	}
	o.Count = max(o.Count, 1)
	if o.Count > 8 {
		return nil, errors.New("Huit créations au plus par demande.")
	}
	most := 2 << 20
	if k.Kind == "video" {
		most = 1280 * 736
		if o.Seconds = max(o.Seconds, 1); o.Seconds > 5 {
			return nil, errors.New("Cinq secondes au plus : ces modèles perdent le fil au-delà.")
		}
	} else {
		o.Seconds = 0
	}
	if o.W < 256 || o.H < 256 || o.W%32 != 0 || o.H%32 != 0 || o.W*o.H > most {
		return nil, fmt.Errorf("Taille %d × %d refusée : chaque côté est un multiple de 32, d'au moins 256, et l'image reste sous %.1f million de points.", o.W, o.H, float64(most)/1e6)
	}
	if o.Seed != nil && (*o.Seed < 0 || *o.Seed > math.MaxInt32) {
		return nil, errors.New("Le numéro de tirage va de 0 à 2 147 483 647.")
	}
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if !s.whole(s.st.Sets[o.Model]) {
		return nil, errors.New("Ce modèle n'est pas encore téléchargé en entier.")
	}
	if k.Only && o.From == "" {
		return nil, fmt.Errorf("%s part d'une image : créez-la d'abord, puis choisissez « Animer ».", k.Name)
	}
	if o.From != "" {
		c := s.items[o.From]
		if !k.From {
			return nil, fmt.Errorf("%s ne sait pas partir d'une image.", k.Name)
		}
		if c == nil || c.Kind != "image" || c.Status != "pret" {
			return nil, errors.New("L'image de départ n'existe plus.")
		}
	}
	n := 0
	for _, c := range s.items {
		if c.Status == "attente" {
			n++
		}
	}
	if n+o.Count > maxQueue {
		return nil, errors.New("Trop de créations en attente.")
	}
	ids := []string{}
	for i := range o.Count {
		seed := rand.Int64N(math.MaxInt32)
		if o.Seed != nil {
			seed = min(*o.Seed+int64(i), math.MaxInt32)
		}
		c := &Creation{ID: newID(), Kind: k.Kind, Model: k.ID, Prompt: o.Prompt, From: o.From, W: o.W, H: o.H, Seconds: o.Seconds, Seed: seed,
			Status: "attente", Added: time.Now().UnixMilli() + int64(i), finished: make(chan struct{})}
		if err := s.keep(c); err != nil {
			return ids, err
		}
		s.items[c.ID] = c
		ids = append(ids, c.ID)
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return ids, nil
}

func newID() string { return fmt.Sprintf("%011x%08x", time.Now().UnixMilli(), rand.Uint32()) }

func (s *Studio) keep(c *Creation) error { return hub.WriteJSON(filepath.Join(s.out, c.ID+".json"), c) }

func (s *Studio) next() *Creation {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	var first *Creation
	for _, c := range s.items {
		if c.Status == "attente" && (first == nil || c.Added < first.Added) {
			first = c
		}
	}
	return first
}

func (c *Creation) frames(k *Maker) int {
	if k.Kind != "video" {
		return 1
	}
	n := c.Seconds * k.FPS
	return (n+k.Every-1)/k.Every*k.Every + 1
}

// load mesure le travail demandé, en millions de points toutes images comprises.
func (c *Creation) load(k *Maker) float64 { return float64(c.W*c.H*c.frames(k)) / 1e6 }

func (s *Studio) do(c *Creation) {
	k := s.maker(c.Model)
	ctx, cancel := context.WithCancel(s.m.ctx)
	defer cancel()
	s.m.mu.Lock()
	if c.Status != "attente" { // arrêtée entre-temps
		s.m.mu.Unlock()
		return
	}
	c.cancel, c.Status, c.Stage = cancel, "en_cours", "chargement"
	s.m.mu.Unlock()
	var err error
	if k == nil {
		err = errMissing
	} else {
		err = s.make(ctx, k, c)
	}
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	switch {
	case err == nil:
		c.Status = "pret"
	case ctx.Err() != nil:
		c.Status = "arrete"
	default:
		c.Status, c.Error = "erreur", err.Error()
		s.m.Log.Warn("création en échec", "modele", c.Model, "erreur", err)
	}
	c.cancel, c.Stage = nil, ""
	_ = s.keep(c)
	close(c.finished)
}

var errEmpty = errors.New("image vide")

func (s *Studio) make(ctx context.Context, k *Maker, c *Creation) error {
	err := s.once(ctx, k, c)
	if errors.Is(err, errEmpty) {
		// Certaines puces graphiques calculent mal le décodage et rendent une image
		// blanche, sans erreur. Le processeur refait cette étape, plus lentement.
		s.m.mu.Lock()
		again := !s.st.Safe[k.ID]
		s.st.Safe[k.ID] = true
		_ = s.save()
		c.Stage, c.Step = "reprise", 0
		s.m.mu.Unlock()
		if again {
			if err = s.m.Unload(ctx, studioID+k.ID); err == nil {
				err = s.once(ctx, k, c)
			}
		}
	}
	if errors.Is(err, errEmpty) {
		return errors.New("Le modèle a rendu une image vide. Essayez une autre description.")
	}
	return err
}

func (s *Studio) once(ctx context.Context, k *Maker, c *Creation) error {
	req := map[string]any{"prompt": c.Prompt, "width": c.W, "height": c.H, "seed": c.Seed,
		// Le moteur écrirait sinon la description en clair dans le fichier.
		"embed_image_metadata": false}
	sp := map[string]any{"sample_method": k.Method, "sample_steps": k.Steps, "guidance": map[string]any{"txt_cfg": k.CFG}}
	if k.Sigmas != nil {
		sp["custom_sigmas"] = k.Sigmas
	}
	if k.Flow > 0 {
		sp["flow_shift"] = k.Flow
	}
	if k.High > 0 {
		req["high_noise_sample_params"] = map[string]any{"sample_steps": k.High}
	}
	req["sample_params"] = sp
	loras := []map[string]any{}
	s.m.mu.Lock()
	for _, f := range s.st.Sets[k.ID] {
		if f.Flag == boost || f.Flag == boostHigh {
			rel, _ := filepath.Rel(s.dir, s.file(f))
			loras = append(loras, map[string]any{"path": filepath.ToSlash(rel), "multiplier": 1, "is_high_noise": f.Flag == boostHigh})
		}
	}
	s.m.mu.Unlock()
	req["lora"] = loras
	kind, ext := "img_gen", ".png"
	if k.Kind == "video" {
		kind, ext = "vid_gen", ".webm"
		delete(req, "embed_image_metadata")
		req["video_frames"], req["fps"], req["output_format"] = c.frames(k), k.FPS, "webm"
		req["vae_tiling_params"] = map[string]any{"enabled": true, "tile_size_w": 256, "tile_size_h": 256, "target_overlap": 0.25}
	} else {
		req["output_format"] = "png"
	}
	if c.From != "" {
		b, err := os.ReadFile(filepath.Join(s.out, c.From+".png"))
		if err != nil {
			return errors.New("L'image de départ n'existe plus.")
		}
		if b, err = fit(b, c.W, c.H); err != nil {
			return err
		}
		if k.Kind == "video" {
			req["init_image"] = b
		} else {
			req["ref_images"] = [][]byte{b}
		}
	}
	p, release, err := s.acquire(ctx, k)
	if err != nil {
		return err
	}
	defer release()
	at := time.Now()
	s.m.mu.Lock()
	c.Started = at.UnixMilli()
	c.Steps = k.Steps + k.High
	c.Guess = s.st.Rate[k.ID] * c.load(k)
	s.m.mu.Unlock()
	t, err := p.Generate(ctx, kind, req, func(t engine.Task) {
		s.m.mu.Lock()
		defer s.m.mu.Unlock()
		if c.Stage = t.Progress.Stage; c.Stage == "sampling" {
			c.Step = t.Progress.Completed
			if t.Progress.Pass > 1 {
				c.Step += k.High
			}
		}
	})
	if err != nil {
		return err
	}
	data := t.Result.Data
	if k.Kind == "image" {
		if len(t.Result.Images) == 0 {
			return errors.New("le moteur n'a rien rendu")
		}
		if data = t.Result.Images[0].Data; blank(data) {
			return errEmpty
		}
		data = signed(data, k.Name)
	}
	if len(data) < 64 {
		return errors.New("le moteur a rendu un fichier vide")
	}
	if err := os.WriteFile(filepath.Join(s.out, c.ID+ext), data, 0o600); err != nil {
		return err
	}
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	c.Took = time.Since(at).Seconds()
	r := c.Took / c.load(k)
	if old := s.st.Rate[k.ID]; old > 0 {
		r = old*0.5 + r*0.5
	}
	s.st.Rate[k.ID] = r
	_ = s.save()
	return nil
}

// acquire donne la mémoire au moteur de création, après avoir libéré le modèle de texte.
func (s *Studio) acquire(ctx context.Context, k *Maker) (*engine.Proc, func(), error) {
	m, id := s.m, studioID+k.ID
	select {
	case m.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	defer func() { <-m.gate }()
	m.mu.Lock()
	if c := m.cur; c != nil && c.id == id && alive(c.proc) {
		defer m.mu.Unlock()
		return c.proc, m.hold(c), nil
	}
	l, safe := s.st.Sets[k.ID], s.st.Safe[k.ID]
	m.mu.Unlock()
	return m.swap(ctx, id, false, func() (*engine.Proc, error) {
		bin, _ := s.Inst.Path()
		if bin == "" {
			m.note("Installation du moteur d'images")
			if err := s.Inst.Install(m.ctx, m.note); err != nil {
				return nil, err
			}
			bin, _ = s.Inst.Path()
		}
		h := m.Machine()
		f := fits(k, l, h)
		c := engine.Comfort{SafeDecode: safe}
		if h.Unified || f.Disk || total(l)+k.Work > plan.Budget(h) {
			c.Relay = true
		}
		if h.Unified { // mémoire commune : sans plafond, le système se mettrait à ramer
			c.MaxGB = float64(plan.Budget(h)) / gib
		}
		parts := []engine.Part{}
		for _, x := range l {
			if x.Flag == boost || x.Flag == boostHigh {
				c.Extras = s.dir
				continue
			}
			parts = append(parts, engine.Part{Flag: x.Flag, Path: s.file(x)})
		}
		m.Log.Info("chargement", "modele", k.ID, "relais", c.Relay, "tranches", f.Disk)
		return engine.StartStudio(m.ctx, bin, filepath.Join(m.Dir, "atelier"), parts, c, m.note)
	})
}

// Cancel arrête une création, en attente ou en cours.
func (s *Studio) Cancel(id string) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	c := s.items[id]
	switch {
	case c == nil:
		return errNoCreation
	case c.Status == "attente":
		c.Status = "arrete"
		close(c.finished)
		return s.keep(c)
	case c.cancel != nil:
		c.cancel()
	}
	return nil
}

var errNoCreation = errors.New("Création inconnue.")

func (s *Studio) Delete(ctx context.Context, id string) error {
	s.m.mu.Lock()
	c := s.items[id]
	s.m.mu.Unlock()
	if c == nil {
		return errNoCreation
	}
	if err := s.Cancel(id); err != nil {
		return err
	}
	select {
	case <-c.finished:
	case <-ctx.Done():
		return ctx.Err()
	}
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	for _, x := range []string{".json", ".png", ".webm", ".mp4"} {
		_ = os.Remove(filepath.Join(s.out, id+x))
	}
	delete(s.items, id)
	return nil
}

// Wait attend la fin d'une création et rend son état.
func (s *Studio) Wait(ctx context.Context, id string) (Creation, error) {
	s.m.mu.Lock()
	c := s.items[id]
	s.m.mu.Unlock()
	if c == nil {
		return Creation{}, errNoCreation
	}
	select {
	case <-c.finished:
	case <-ctx.Done():
		return Creation{}, ctx.Err()
	}
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	return *c, nil
}

// File donne le chemin du résultat. mp4 : converti avec ffmpeg, s'il est installé.
func (s *Studio) File(ctx context.Context, id string, mp4 bool) (string, error) {
	s.m.mu.Lock()
	c := s.items[id]
	ok := c != nil && c.Status == "pret"
	s.m.mu.Unlock()
	if !ok {
		return "", errNoCreation
	}
	if c.Kind == "image" {
		return filepath.Join(s.out, id+".png"), nil
	}
	in := filepath.Join(s.out, id+".webm")
	if !mp4 {
		return in, nil
	}
	bin := ffmpeg()
	if bin == "" {
		return "", errors.New("Pour obtenir un MP4, installez ffmpeg, puis réessayez.")
	}
	s.conv.Lock()
	defer s.conv.Unlock()
	out := filepath.Join(s.out, id+".mp4")
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	tmp := filepath.Join(s.out, id+".tmp.mp4")
	defer os.Remove(tmp)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if b, err := exec.CommandContext(ctx, bin, "-nostdin", "-y", "-v", "error", "-i", in, "-c:v", "libx264", "-crf", "16", "-pix_fmt", "yuv420p", "-c:a", "aac", "-movflags", "+faststart", tmp).CombinedOutput(); err != nil {
		return "", fmt.Errorf("Conversion en MP4 impossible : %.200s", strings.TrimSpace(string(b)))
	}
	return out, hub.Rename(tmp, out)
}

// ffmpeg est cherché aussi là où Homebrew l'installe : une application lancée hors
// du Terminal ne connaît pas ces dossiers.
func ffmpeg() string {
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	for _, p := range []string{"/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// ---- Images ----

// blank reconnaît une image d'une seule teinte, signe d'un calcul raté.
func blank(b []byte) bool {
	im, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return true
	}
	r := im.Bounds()
	lo, hi := uint32(math.MaxUint32), uint32(0)
	for y := r.Min.Y; y < r.Max.Y; y += 3 {
		for x := r.Min.X; x < r.Max.X; x += 3 {
			a, b, c, _ := im.At(x, y).RGBA()
			lo, hi = min(lo, a, b, c), max(hi, a, b, c)
		}
	}
	return hi-lo < 3<<8
}

// signed inscrit dans le fichier qu'il a été créé par une IA, sans la description.
func signed(b []byte, model string) []byte {
	const head = 8 + 25 // signature du format, puis première section
	if len(b) < head {
		return b
	}
	txt := append([]byte("tEXtSoftware\x00"), "ZOKAS COLOSSE - AI-generated image ("+model+")"...)
	c := binary.BigEndian.AppendUint32(nil, uint32(len(txt)-4))
	c = append(c, txt...)
	c = binary.BigEndian.AppendUint32(c, crc32.ChecksumIEEE(txt))
	return slices.Concat(b[:head], c, b[head:])
}

// fit recadre une image au centre et la met à la taille demandée, en moyennant les
// points : les modèles exigent les dimensions exactes.
func fit(b []byte, w, h int) ([]byte, error) {
	im, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, errors.New("Image de départ illisible.")
	}
	r := im.Bounds()
	if r.Dx() == w && r.Dy() == h {
		return b, nil
	}
	k := min(float64(r.Dx())/float64(w), float64(r.Dy())/float64(h))
	x0, y0 := float64(r.Min.X)+(float64(r.Dx())-k*float64(w))/2, float64(r.Min.Y)+(float64(r.Dy())-k*float64(h))/2
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			var s [3]uint64
			n := uint64(0)
			ya, xa := int(y0+k*float64(y)), int(x0+k*float64(x))
			yb, xb := max(int(y0+k*float64(y+1)), ya+1), max(int(x0+k*float64(x+1)), xa+1)
			for v := ya; v < min(yb, r.Max.Y); v++ {
				for u := xa; u < min(xb, r.Max.X); u++ {
					a, b, c, _ := im.At(u, v).RGBA()
					s[0], s[1], s[2], n = s[0]+uint64(a), s[1]+uint64(b), s[2]+uint64(c), n+1
				}
			}
			n = max(n, 1) << 8
			out.SetRGBA(x, y, color.RGBA{uint8(s[0] / n), uint8(s[1] / n), uint8(s[2] / n), 255})
		}
	}
	var buf bytes.Buffer
	err = png.Encode(&buf, out)
	return buf.Bytes(), err
}

// ---- Décrire ----

// MakerView est un modèle de création, vu depuis cette machine.
type MakerView struct {
	ID      string  `json:"id"`
	Kind    string  `json:"kind"`
	Name    string  `json:"name"`
	What    string  `json:"what"`
	License string  `json:"license"`
	URL     string  `json:"license_url"`
	Limits  string  `json:"limits"`
	From    bool    `json:"from"`
	Sound   bool    `json:"sound"`
	Size    int64   `json:"size"`
	Need    int64   `json:"need"` // mémoire
	Fits    bool    `json:"fits"`
	Disk    bool    `json:"disk"`    // lu par tranches sur le disque
	Reading float64 `json:"reading"` // secondes de lecture par création, estimées
	Only    bool    `json:"only"`
	Missing int64   `json:"missing"` // place à libérer avant de le télécharger
	Best    bool    `json:"best"`
	Status  string  `json:"status"` // absent, pret, telechargement, attente, verification, pause, erreur
	Done    int64   `json:"done"`
	Bytes   float64 `json:"bytes"` // débit
	Error   string  `json:"error"`
	Loaded  bool    `json:"loaded"`
	Rate    float64 `json:"rate"`
	FPS     int     `json:"fps"`
	Every   int     `json:"every"`
}

type StudioView struct {
	Engine int                `json:"engine"`
	Own    bool               `json:"own"`
	Say    string             `json:"say"`
	MP4    bool               `json:"mp4"`
	Free   int64              `json:"free"`
	Makers []MakerView        `json:"makers"`
	Items  []Creation         `json:"items"`
	Shapes map[string][]Shape `json:"shapes"`
}

func (s *Studio) View() StudioView {
	h := s.m.Machine()
	bin, n := s.Inst.Path()
	v := StudioView{Engine: n, Own: bin != "" && n == 0, MP4: ffmpeg() != "", Free: h.DiskFree, Shapes: Shapes, Makers: []MakerView{}, Items: []Creation{}}
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	v.Say = s.m.say
	best := map[string]bool{}
	for i := range s.Makers {
		k := &s.Makers[i]
		l, added := s.st.Sets[k.ID]
		f := fits(k, l, h)
		if !added {
			l, f = s.choose(k, h)
		}
		o := MakerView{ID: k.ID, Kind: k.Kind, Name: k.Name, What: k.What, License: k.License, URL: k.LicenseURL, Limits: k.Limits, From: k.From, Sound: k.Sound,
			Size: total(l), Need: f.Need, Fits: f.OK, Disk: f.Disk, Only: k.Only, Status: "absent", Done: s.have(l), Rate: s.st.Rate[k.ID], FPS: k.FPS, Every: k.Every}
		if f.Disk && h.DiskSpeed > 0 {
			o.Reading = float64(f.Read) / h.DiskSpeed
		}
		if f.OK && !best[k.Kind] {
			best[k.Kind], o.Best = true, true
		}
		if left := o.Size - o.Done; left > 0 {
			o.Missing = max(left+plan.Reserve-h.DiskFree, 0)
		}
		if added {
			o.Status = "pause"
			if j := s.m.jobs[studioID+k.ID]; s.whole(l) {
				o.Status = "pret"
			} else if j != nil && j.on {
				o.Status, _ = j.p.Phase.Load().(string)
				o.Bytes = j.rate
			} else if j != nil && j.err != "" {
				o.Status, o.Error = "erreur", j.err
			}
		}
		c := s.m.cur
		o.Loaded = c != nil && c.id == studioID+k.ID && alive(c.proc)
		v.Makers = append(v.Makers, o)
	}
	for _, c := range s.items {
		v.Items = append(v.Items, *c)
	}
	slices.SortFunc(v.Items, func(a, b Creation) int { return cmp.Compare(b.Added, a.Added) })
	return v
}
