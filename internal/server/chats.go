// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zokastech/zokas-colosse/internal/hub"
)

// chats garde les discussions, une par fichier, lisibles par la personne seule.
type chats struct {
	dir string
	mu  sync.Mutex
}

type chatHead struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Model   string `json:"model"`
	Updated int64  `json:"updated"`
}

var errNoChat = errors.New("Discussion introuvable.")

var reChat = regexp.MustCompile(`^[a-z0-9]{8,40}$`)

func (c *chats) path(id string) (string, error) {
	if !reChat.MatchString(id) {
		return "", errNoChat
	}
	return filepath.Join(c.dir, id+".json"), nil
}

func (c *chats) list() ([]chatHead, error) {
	out := []chatHead{}
	l, err := os.ReadDir(c.dir)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	for _, f := range l {
		id, ok := strings.CutSuffix(f.Name(), ".json")
		if !ok || !reChat.MatchString(id) {
			continue
		}
		b, e := os.ReadFile(filepath.Join(c.dir, f.Name()))
		var h chatHead
		if e != nil || json.Unmarshal(b, &h) != nil {
			continue // fichier abîmé : il n'empêche pas de lire les autres
		}
		h.ID = id
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b chatHead) int { return cmp.Compare(b.Updated, a.Updated) })
	return out, err
}

func (c *chats) get(id string) (json.RawMessage, error) {
	p, err := c.path(id)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errNoChat
	}
	return b, err
}

func (c *chats) put(id string, r *http.Request) error {
	p, err := c.path(id)
	if err != nil {
		return err
	}
	var v map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		if e := new(http.MaxBytesError); errors.As(err, &e) {
			return errors.New("Discussion trop longue pour être enregistrée. Commencez-en une nouvelle.")
		}
		return errors.New("Discussion illisible.")
	}
	if v == nil {
		return errors.New("Discussion illisible.")
	}
	v["id"], _ = json.Marshal(id)
	v["updated"], _ = json.Marshal(time.Now().UnixMilli())
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return err
	}
	return hub.WriteJSON(p, v)
}

func (c *chats) remove(id string) error {
	p, err := c.path(id)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err = os.Remove(p); errors.Is(err, os.ErrNotExist) {
		return errNoChat
	}
	return err
}
