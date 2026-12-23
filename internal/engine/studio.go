// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Part est un fichier d'un modèle d'images ou de vidéos, avec l'option du moteur
// qui le reçoit.
type Part struct{ Flag, Path string }

// Comfort règle la place prise par un modèle d'images ou de vidéos.
type Comfort struct {
	// MaxGB est la mémoire que le moteur peut prendre, en Gio ; 0 : il décide.
	MaxGB float64
	// Relay : chaque partie est relue sur le disque quand vient son tour, puis
	// libérée. Le modèle entier n'est jamais en mémoire en une fois.
	Relay bool
	// SafeDecode fait la dernière étape, le décodage, sur le processeur.
	SafeDecode bool
	// Extras est le dossier des accélérateurs, demandés avec chaque travail.
	Extras string
}

// StartStudio lance le moteur d'images et de vidéos. work est un dossier vide :
// le moteur y cherche ses propres modèles, il ne doit rien trouver.
func StartStudio(ctx context.Context, bin, work string, parts []Part, c Comfort, say func(string)) (*Proc, error) {
	addr, port, err := free()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(work, 0o700); err != nil {
		return nil, err
	}
	// Ce moteur ne lit pas sa clé dans l'environnement : elle passe par un fichier
	// réservé à ce compte, effacé dès que le moteur a démarré.
	key := secret()
	file := filepath.Join(work, "cle")
	if err := os.WriteFile(file, []byte(key), 0o600); err != nil {
		return nil, err
	}
	defer os.Remove(file)
	args := []string{"--listen-ip", "127.0.0.1", "--listen-port", port, "--api-key-file", file}
	for _, p := range parts {
		args = append(args, p.Flag, p.Path)
	}
	if c.Relay {
		args = append(args, "--params-backend", "disk")
	}
	if c.MaxGB > 0 {
		args = append(args, "--max-vram", strconv.FormatFloat(c.MaxGB, 'f', 1, 64))
	}
	if c.Extras != "" {
		args = append(args, "--lora-model-dir", c.Extras)
	}
	if c.SafeDecode {
		args = append(args, "--backend", "vae=cpu")
	}
	return run(ctx, bin, work, addr, key, "/sdcpp/v1/models/status", args, nil, say)
}

// Task est un travail confié au moteur d'images et de vidéos.
type Task struct {
	ID       string `json:"id"`
	Status   string `json:"status"` // queued, generating, completed, failed, cancelled
	Progress struct {
		Stage     string `json:"stage"`
		Pass      int    `json:"pass"`
		Completed int    `json:"completed"`
		Total     int    `json:"total"`
	} `json:"progress"`
	Result *struct {
		Images []struct {
			Data []byte `json:"b64_json"`
		} `json:"images"`
		Data   []byte `json:"b64_json"`
		Frames int    `json:"frame_count"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

var local = &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 2 * time.Minute}

func (p *Proc) ask(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	r, err := http.NewRequestWithContext(ctx, method, p.URL+path, body)
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+p.Key)
	r.Header.Set("Content-Type", "application/json")
	res, err := local.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<30))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error   any    `json:"error"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(b, &e)
		if e.Message == "" {
			e.Message = fmt.Sprint(e.Error)
		}
		return fmt.Errorf("le moteur refuse la demande (%d) : %.300s", res.StatusCode, e.Message)
	}
	return json.Unmarshal(b, out)
}

// Generate confie un travail et attend sa fin. kind vaut « img_gen » ou
// « vid_gen ». Si ctx est annulé, le moteur est prévenu.
func (p *Proc) Generate(ctx context.Context, kind string, req any, see func(Task)) (Task, error) {
	var t Task
	if err := p.ask(ctx, "POST", "/sdcpp/v1/"+kind, req, &t); err != nil {
		return t, p.why(err)
	}
	path := "/sdcpp/v1/jobs/" + t.ID
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for miss := 0; ; {
		select {
		case <-ctx.Done():
			c, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			_ = p.ask(c, "POST", path+"/cancel", struct{}{}, &struct{}{})
			return t, ctx.Err()
		case <-p.done:
			return t, p.why(errors.New("arrêt"))
		case <-tick.C:
		}
		var n Task
		if err := p.ask(ctx, "GET", path, nil, &n); err != nil {
			if miss++; miss > 20 && ctx.Err() == nil {
				return t, p.why(err)
			}
			continue
		}
		t, miss = n, 0
		switch t.Status {
		case "completed":
			if t.Result == nil {
				return t, errors.New("le moteur n'a rien rendu")
			}
			return t, nil
		case "failed", "cancelled":
			msg := "travail arrêté"
			if t.Error != nil {
				msg = t.Error.Message
			}
			return t, p.why(errors.New(msg))
		}
		see(t)
	}
}

// why cherche dans le journal la vraie cause d'un échec.
func (p *Proc) why(err error) error {
	l := p.Log()
	if len(l) > 80 {
		l = l[len(l)-80:]
	}
	if e := explain(l, nil); e.Error() == "mémoire insuffisante" {
		return e
	}
	select {
	case <-p.done:
		return explain(l, nil)
	default:
		return err
	}
}
