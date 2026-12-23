// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/zokastech/zokas-colosse/internal/hub"
	"github.com/zokastech/zokas-colosse/internal/hw"
	"github.com/zokastech/zokas-colosse/internal/plan"
)

// Taken est une chose que COLOSSE garde sur le disque.
type Taken struct {
	Kind string `json:"kind"` // texte, image, video, moteurs
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"` // rendu si on le supprime
	// Shared est la part gardée après suppression, car un autre modèle s'en sert.
	Shared int64 `json:"shared"`
	Whole  bool  `json:"whole"` // téléchargé en entier
	Busy   bool  `json:"busy"`  // en train de servir
}

// Space dit ce que COLOSSE occupe, et ce qui peut être rendu.
type Space struct {
	Free      int64   `json:"free"`
	Held      int64   `json:"held"` // supprimé, mais encore retenu par le système
	Reserve   int64   `json:"reserve"`
	Used      int64   `json:"used"`
	Creations int64   `json:"creations"` // images et vidéos créées
	Items     []Taken `json:"items"`     // du plus gros au plus petit
}

func (s *Studio) Space() Space {
	m := s.m
	o := Space{Free: m.Machine().DiskFree, Held: hw.Held(m.Models), Reserve: plan.Reserve, Items: []Taken{}}
	old := m.Inst.Old() + s.Inst.Old()
	m.mu.Lock()
	defer m.mu.Unlock()
	busy := func(id string) bool { return m.cur != nil && m.cur.id == id && m.cur.refs > 0 }
	for id, x := range m.list {
		t := Taken{Kind: "texte", ID: id, Name: id, Size: hub.Have(m.dir(id), x.Variant), Whole: m.ready(id), Busy: busy(id)}
		if x.Vision != nil {
			t.Size += hub.Have(m.dir(id), *x.Vision)
		}
		o.Items = append(o.Items, t)
		o.Used += t.Size
	}
	seen := map[string]int{}
	for _, f := range s.sets() {
		seen[f.key()]++
	}
	for id, l := range s.st.Sets {
		t := Taken{Kind: "image", ID: id, Name: id, Whole: s.whole(l), Busy: busy(studioID + id)}
		if k := s.maker(id); k != nil {
			t.Kind, t.Name = k.Kind, k.Name
		}
		for _, f := range l {
			if n := s.have([]File{f}); seen[f.key()] > 1 {
				t.Shared += n
			} else {
				t.Size += n
			}
		}
		o.Items = append(o.Items, t)
		o.Used += t.Size
	}
	for k := range seen {
		if seen[k] > 1 { // une partie commune ne compte qu'une fois
			if v, ok := s.st.Parts[k]; ok {
				for _, f := range s.sets() {
					if f.key() == k {
						o.Used += hub.Have(s.home(f), v)
						break
					}
				}
			}
		}
	}
	if old > 0 {
		o.Items = append(o.Items, Taken{Kind: "moteurs", ID: "moteurs", Name: "Anciennes versions des moteurs", Size: old, Whole: true})
		o.Used += old
	}
	es, _ := os.ReadDir(s.out)
	for _, e := range es {
		if i, err := e.Info(); err == nil && i.Mode().IsRegular() {
			o.Creations += i.Size()
		}
	}
	o.Used += o.Creations
	slices.SortFunc(o.Items, func(a, b Taken) int { return cmp.Or(cmp.Compare(b.Size, a.Size), cmp.Compare(a.ID, b.ID)) })
	return o
}

// Release demande au système la place qu'il retient, et dit combien il en a rendu.
func (s *Studio) Release(ctx context.Context) (int64, error) {
	before := hw.Free(s.m.Models)
	if err := hw.Release(ctx, max(hw.Held(s.m.Models), 1<<30)); err != nil {
		return 0, err
	}
	n := hw.Free(s.m.Models) - before
	for range 20 { // la place revient quelques secondes après
		if n > 1<<28 || ctx.Err() != nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
		n = hw.Free(s.m.Models) - before
	}
	return max(n, 0), nil
}

// CleanEngines efface les anciennes versions des moteurs, jamais celle qui sert.
func (s *Studio) CleanEngines(ctx context.Context) error {
	select {
	case s.m.gate <- struct{}{}: // aucun moteur n'est installé ou lancé pendant ce temps
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.m.gate }()
	m := s.m
	m.mu.Lock()
	c := m.cur
	m.mu.Unlock()
	keep := ""
	if c != nil { // un modèle chargé peut encore tourner sur l'ancienne version
		keep = filepath.Clean(c.proc.Bin())
	}
	return errors.Join(m.Inst.Clean(keep), s.Inst.Clean(keep))
}
