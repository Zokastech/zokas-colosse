// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

// Package plan dit, avant tout téléchargement, si un modèle tournera sur la
// machine, comment, et à quelle vitesse au moins.
package plan

import (
	"fmt"

	"github.com/zokastech/zokas-colosse/internal/gguf"
	"github.com/zokastech/zokas-colosse/internal/hw"
)

type Mode string

const (
	Memory Mode = "memoire"    // tient en mémoire : pleine vitesse
	Stream Mode = "flux"       // experts lus sur le disque à la demande
	Slow   Mode = "lent"       // modèle dense plus gros que la mémoire : relu à chaque mot
	Never  Mode = "impossible" // la part fixe dépasse la mémoire
)

type Plan struct {
	Mode    Mode  `json:"mode"`
	Context int   `json:"context"`
	Budget  int64 `json:"budget"` // mémoire laissée au modèle
	Fixed   int64 `json:"fixed"`  // toujours en mémoire, contexte compris
	Cache   int64 `json:"cache"`  // experts gardés en mémoire
	Read    int64 `json:"read"`   // octets lus au plus par mot
	// MinSpeed est la vitesse que le disque permet au moins, en jetons par seconde.
	// 0 : le disque n'est pas la limite, ou n'est pas encore mesuré.
	MinSpeed float64 `json:"min_speed"`
	DiskOK   bool    `json:"disk_ok"`
	Missing  int64   `json:"missing"` // place à libérer
	Text     string  `json:"text"`
	Helper   bool    `json:"helper"` // fichier d'appoint, pas un modèle
}

const (
	gib = 1 << 30
	// Reserve est la place toujours laissée libre : un disque plein bloque macOS.
	Reserve = 10 * gib
)

// Budget est la mémoire que le modèle peut prendre sans étouffer le système.
func Budget(m hw.Machine) int64 {
	// Sous 6 Go, garder 3 Go ne laisserait rien : le système et le modèle partagent.
	b := m.RAM - max(min(3*gib, m.RAM/2), m.RAM/5)
	if m.Bits == 32 {
		// Un programme 32 bits ne voit que 2 Go, système compris.
		b = min(b, 5*gib/4)
	}
	if m.Unified {
		// macOS limite ce que la puce graphique peut réserver.
		lim := m.RAM * 2 / 3
		if m.RAM > 36*gib {
			lim = m.RAM * 3 / 4
		}
		b = min(b, lim)
	}
	return max(b, 0) + m.VRAM*9/10
}

// compute est la place des tampons de calcul du moteur : moindre pour un petit modèle.
func compute(total int64) int64 { return min(max(total/2, gib/4), 3*gib/2) }

// Make calcule le plan. have est la part déjà téléchargée ; ctx à 0 laisse choisir.
func Make(in gguf.Info, m hw.Machine, have int64, ctx int) Plan {
	p := Plan{Budget: Budget(m)}
	need := in.Total - have + Reserve
	if have >= in.Total {
		need = 0
	}
	p.DiskOK = m.DiskFree >= need
	if !p.DiskOK {
		p.Missing = need - m.DiskFree
	}
	if in.Helper() {
		p.Mode, p.Helper = Never, true
		p.Text = "Ce fichier accompagne un modèle pour l'accélérer ou lire des images. Seul, il ne sait pas répondre : supprimez-le et choisissez une autre version."
		return p
	}
	limit := in.Context
	if limit == 0 {
		limit = 8192
	}
	sizes := []int{32768, 16384, 8192, 4096}
	if ctx > 0 {
		sizes = []int{ctx}
	}
	for i, c := range sizes {
		c = min(c, limit)
		p.Context = c
		p.Fixed = in.Fixed + compute(in.Total) + in.KVPerToken*int64(c)
		// Le contexte cède la place avant le modèle : au plus un huitième du budget.
		if p.Fixed+in.Expert <= p.Budget || in.KVPerToken*int64(c) <= p.Budget/8 || i == len(sizes)-1 {
			break
		}
	}
	switch {
	case p.Fixed+in.Expert <= p.Budget:
		p.Mode, p.Cache = Memory, in.Expert
		p.Text = "Tient en mémoire : pleine vitesse."
	case in.Expert > 0 && p.Fixed <= p.Budget:
		p.Mode, p.Cache = Stream, p.Budget-p.Fixed
		active := float64(in.Expert) * float64(max(in.ExpertsUse, 1)) / float64(max(in.Experts, 1))
		// Hypothèse prudente : chaque expert a la même chance de servir. En vrai,
		// certains reviennent souvent et sont déjà en mémoire.
		p.Read = int64(active * (1 - float64(p.Cache)/float64(in.Expert)))
		p.Text = "Plus gros que la mémoire : les parties utiles sont lues sur le disque au fur et à mesure."
	case in.Expert > 0:
		p.Mode = Never
		p.Text = fmt.Sprintf("Sa partie fixe demande %s de mémoire, et %s sont disponibles pour un modèle.", GB(p.Fixed), GB(p.Budget))
	case in.KVPerToken*int64(p.Context)+compute(in.Total)+in.Fixed/int64(max(in.Layers, 1)) > p.Budget:
		p.Mode = Never
		p.Text = "Même une seule de ses couches ne tient pas en mémoire avec son contexte."
	default:
		// Parcouru dans l'ordre, un modèle dense trop gros chasse sans cesse de la
		// mémoire ce qu'il va relire : il faut compter une lecture entière par mot.
		p.Mode, p.Read = Slow, in.Fixed
		p.Text = "Modèle dense plus gros que la mémoire : il est relu en entier à chaque mot. Préférez un modèle à experts."
	}
	if p.Read > 0 && m.DiskSpeed > 0 {
		p.MinSpeed = m.DiskSpeed / float64(p.Read)
	}
	if !p.DiskOK {
		p.Text = fmt.Sprintf("Libérez encore %s sur le disque (%s à télécharger, %s gardés libres). ", GB(p.Missing), GB(in.Total-have), GB(Reserve)) + p.Text
	}
	return p
}

// GB écrit une taille comme le Finder, en milliards d'octets.
func GB(n int64) string {
	g := float64(n) / 1e9
	if g < 10 {
		return fmt.Sprintf("%.1f Go", g)
	}
	return fmt.Sprintf("%.0f Go", g)
}
