// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"
)

// talk ouvre une discussion dans le terminal. Il se sert du COLOSSE déjà lancé,
// ou en lance un le temps de la discussion.
func talk(ctx context.Context, want string) error {
	host, port, err := net.SplitHostPort(env("COLOSSE_ADDR", "127.0.0.1:17900"))
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	base := "http://" + net.JoinHostPort(host, port)
	hc := &http.Client{Transport: &http.Transport{Proxy: nil}}
	alive := func() bool {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		q, _ := http.NewRequestWithContext(c, "GET", base+"/healthz", nil)
		r, err := hc.Do(q)
		if err != nil {
			return false
		}
		r.Body.Close()
		return r.StatusCode == 200
	}
	if !alive() {
		c, cancel := context.WithCancel(ctx)
		end := make(chan error, 1)
		go func() { end <- serve(c, false) }()
		defer func() { cancel(); <-end }()
		for !alive() {
			select {
			case err := <-end:
				end <- nil
				return err
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	ask := func(ctx context.Context, method, path string, in any) (*http.Response, error) {
		var body io.Reader
		if in != nil {
			b, err := json.Marshal(in)
			if err != nil {
				return nil, err
			}
			body = bytes.NewReader(b)
		}
		q, err := http.NewRequestWithContext(ctx, method, base+path, body)
		if err != nil {
			return nil, err
		}
		q.Header.Set("Content-Type", "application/json")
		if k := os.Getenv("COLOSSE_KEY"); k != "" {
			q.Header.Set("Authorization", "Bearer "+k)
		}
		r, err := hc.Do(q)
		if err != nil {
			return nil, err
		}
		if r.StatusCode != 200 {
			defer r.Body.Close()
			var e struct{ Error struct{ Message string } }
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&e)
			if e.Error.Message == "" {
				e.Error.Message = r.Status
			}
			return nil, errors.New(e.Error.Message)
		}
		return r, nil
	}

	r, err := ask(ctx, "GET", "/v1/models", nil)
	if err != nil {
		return err
	}
	var l struct {
		Data []struct {
			ID     string
			Loaded bool
		}
	}
	err = json.NewDecoder(r.Body).Decode(&l)
	r.Body.Close()
	if err != nil {
		return err
	}
	if len(l.Data) == 0 {
		return errors.New("aucun modèle prêt. Lancez « colosse » et téléchargez-en un")
	}
	model := l.Data[0].ID
	var names []string
	found := want == ""
	for _, m := range l.Data {
		names = append(names, m.ID)
		if want == "" && m.Loaded || m.ID == want {
			model, found = m.ID, true
		}
	}
	if !found {
		return fmt.Errorf("modèle inconnu : %s. Prêts : %s", want, strings.Join(names, ", "))
	}
	fmt.Printf("\n%s. Ctrl+C arrête une réponse. /effacer recommence, /quitter sort.\n", model)

	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	var hist []msg
	in := make(chan string)
	go func() {
		defer close(in)
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(nil, 8<<20)
		for sc.Scan() {
			in <- sc.Text()
		}
	}()
	intr := make(chan os.Signal, 1)
	signal.Notify(intr, os.Interrupt)
	defer signal.Stop(intr)
	for {
		fmt.Print("\n> ")
		var text string
		select {
		case t, ok := <-in:
			if !ok {
				fmt.Println()
				return nil
			}
			text = strings.TrimSpace(t)
		case <-intr:
			fmt.Println()
			return nil
		case <-ctx.Done():
			return nil
		}
		switch text {
		case "":
			continue
		case "/quitter":
			return nil
		case "/effacer":
			hist = nil
			continue
		}
		hist = append(hist, msg{"user", text})
		c, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			select {
			case <-intr:
				cancel()
			case <-done:
			}
		}()
		full, err := func() (string, error) {
			r, err := ask(c, "POST", "/v1/chat/completions", map[string]any{"model": model, "messages": hist, "stream": true})
			if err != nil {
				return "", err
			}
			defer r.Body.Close()
			return stream(r.Body, os.Stdout)
		}()
		stopped := c.Err() != nil
		close(done)
		cancel()
		fmt.Println()
		if err != nil && !stopped {
			fmt.Println("Erreur :", err)
		}
		if full == "" { // rien à retenir : la question sera reposée
			hist = hist[:len(hist)-1]
		} else {
			hist = append(hist, msg{"assistant", full})
		}
	}
}

// stream affiche une réponse au fil de l'eau et rend son texte, sans le raisonnement.
func stream(r io.Reader, w io.Writer) (string, error) {
	var full strings.Builder
	thinking := false
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 8<<20)
	for sc.Scan() {
		d, ok := strings.CutPrefix(sc.Text(), "data:")
		if d = strings.TrimSpace(d); !ok || d == "[DONE]" {
			continue
		}
		var v struct {
			Error   *struct{ Message string }
			Choices []struct {
				Delta struct {
					Content string
					Think   string `json:"reasoning_content"`
				}
			}
		}
		if err := json.Unmarshal([]byte(d), &v); err != nil {
			return full.String(), err
		}
		if v.Error != nil {
			return full.String(), errors.New(v.Error.Message)
		}
		if len(v.Choices) == 0 {
			continue
		}
		x := v.Choices[0].Delta
		if x.Think != "" {
			if !thinking {
				thinking = true
				fmt.Fprintln(w, "[réflexion]")
			}
			fmt.Fprint(w, clean(x.Think))
		}
		if x.Content != "" {
			if thinking {
				thinking = false
				fmt.Fprint(w, "\n[réponse]\n")
			}
			full.WriteString(x.Content)
			fmt.Fprint(w, clean(x.Content))
		}
	}
	return full.String(), sc.Err()
}

// clean retire les caractères de contrôle : un modèle ne doit pas piloter le terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' && r != '\t' || r >= 127 && r < 160 {
			return -1
		}
		return r
	}, s)
}
