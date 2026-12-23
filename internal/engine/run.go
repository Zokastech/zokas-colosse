// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zokastech/zokas-colosse/internal/plan"
)

// Proc est un moteur en marche, avec un modèle chargé.
type Proc struct {
	URL   string
	Key   string
	Tries []string // réglages abandonnés avant celui-ci
	cmd   *exec.Cmd
	done  chan struct{}
	log   *tail
}

type tail struct {
	mu sync.Mutex
	l  []string
}

func (t *tail) add(s string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.l = append(t.l, s); len(t.l) > 400 {
		t.l = t.l[len(t.l)-300:]
	}
}
func (t *tail) all() []string { t.mu.Lock(); defer t.mu.Unlock(); return append([]string{}, t.l...) }

func (p *Proc) Log() []string         { return p.log.all() }
func (p *Proc) Done() <-chan struct{} { return p.done }

type try struct {
	what string
	args []string
}

// tries donne les réglages, du plus rapide au plus prudent. Un moteur qui manque de
// mémoire est relancé avec le suivant au lieu de laisser une erreur à l'écran.
func tries(pl plan.Plan) []try {
	ctx := func(n int) []string { return []string{"-c", strconv.Itoa(n)} }
	half := max(pl.Context/2, 2048)
	moe := []string{}
	switch pl.Mode {
	case plan.Memory:
		moe = []string{"--moe-cache-fit"}
	case plan.Stream:
		// -nr : réorganisés pour le processeur, les poids seraient recopiés en
		// mémoire au lieu d'être lus dans le fichier.
		moe = []string{"--moe-cache-fit", "-nr"}
	}
	out := []try{
		{"réglage normal", append(ctx(pl.Context), moe...)},
		{"contexte réduit et plus de marge", append(append(ctx(half), moe...), "-fitt", "3072")},
		{"sans carte graphique", append(ctx(half), "-ngl", "0", "-lm", "mmap", "-nr", "--no-warmup", "-ub", "256")},
	}
	if pl.Mode == plan.Slow {
		return out[2:] // la carte graphique ne peut pas tenir plus que la mémoire
	}
	return out
}

// Start charge un modèle et attend qu'il réponde. En cas d'échec, le moteur arrêté
// est rendu avec l'erreur : son journal aide à comprendre.
func Start(ctx context.Context, bin, model, alias string, pl plan.Plan, say func(string)) (*Proc, error) {
	var tried []string
	var last error
	var dead *Proc // gardé pour montrer son journal
	for i, t := range tries(pl) {
		if i > 0 {
			say("Nouvel essai : " + t.what)
		}
		p, err := start(ctx, bin, model, alias, pl, t.args, say)
		if err == nil {
			p.Tries = tried
			return p, nil
		}
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		last, dead = err, p
		tried = append(tried, t.what+" : "+err.Error())
		var no *exec.Error
		if errors.As(err, &no) || errors.Is(err, errModel) {
			break // recommencer n'y changerait rien
		}
	}
	return dead, last
}

var errModel = errors.New("modèle refusé par le moteur")

func start(ctx context.Context, bin, model, alias string, pl plan.Plan, extra []string, say func(string)) (*Proc, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	addr := l.Addr().String()
	_ = l.Close()
	_, port, _ := net.SplitHostPort(addr)
	k := make([]byte, 24)
	_, _ = rand.Read(k)
	p := &Proc{URL: "http://" + addr, Key: hex.EncodeToString(k), done: make(chan struct{}), log: &tail{}}
	args := []string{"-m", model, "-a", alias, "--host", "127.0.0.1", "--port", port, "-np", "1", "--jinja", "--no-ui", "--offline",
		// Par défaut le moteur garde jusqu'à 8 Go d'anciennes discussions : trop pour une petite machine.
		"--cache-ram", strconv.FormatInt(min(max(pl.Budget>>20/16, 0), 1024), 10)}
	args = append(args, extra...)
	p.cmd = exec.Command(bin, args...)
	// La clé passe par l'environnement : les autres comptes ne la voient pas dans la liste des programmes.
	p.cmd.Env = append(os.Environ(), "LLAMA_API_KEY="+p.Key, "LD_LIBRARY_PATH="+filepath.Dir(bin)+":"+os.Getenv("LD_LIBRARY_PATH"))
	p.cmd.Dir = filepath.Dir(bin)
	group(p.cmd)
	r, w := io.Pipe()
	p.cmd.Stdout, p.cmd.Stderr = w, w
	p.log.add("$ llama-server " + strings.Join(args, " "))
	if err := p.cmd.Start(); err != nil {
		return nil, err
	}
	remember(p.cmd.Process.Pid)
	read := make(chan struct{})
	go func() {
		defer close(read)
		s := bufio.NewScanner(r)
		s.Buffer(make([]byte, 64<<10), 4<<20)
		for s.Scan() {
			p.log.add(s.Text())
		}
		_, _ = io.Copy(io.Discard, r)
	}()
	var exit error
	go func() {
		exit = p.cmd.Wait()
		_ = w.Close()
		<-read
		remember(0)
		close(p.done)
	}()
	if runtime.GOOS == "darwin" { // l'ordinateur ne s'endort pas tant qu'un modèle est chargé
		go func() { _ = exec.Command("/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(p.cmd.Process.Pid)).Run() }()
	}
	say("Chargement du modèle")
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	client := &http.Client{Timeout: 5 * time.Second}
	for {
		select {
		case <-ctx.Done():
			p.Stop()
			return nil, context.Cause(ctx)
		case <-p.done:
			return p, explain(p.log.all(), exit)
		case <-tick.C:
			if res, err := client.Get(p.URL + "/health"); err == nil {
				res.Body.Close()
				if res.StatusCode == 200 {
					return p, nil
				}
			}
		}
	}
}

func explain(log []string, exit error) error {
	all := strings.ToLower(strings.Join(log, "\n"))
	has := func(l ...string) bool {
		for _, s := range l {
			if strings.Contains(all, s) {
				return true
			}
		}
		return false
	}
	switch {
	case has("unknown model architecture"):
		return fmt.Errorf("%w : cette famille est trop récente pour le moteur installé. Mettez le moteur à jour", errModel)
	case has("invalid magic", "failed to read", "corrupted", "missing tensor", "tensor data is not within"):
		return fmt.Errorf("%w : fichier incomplet ou abîmé", errModel)
	case has("error: invalid argument", "error: unknown argument"):
		return errors.New("moteur trop ancien : mettez-le à jour")
	case has("out of memory", "insufficient memory", "failed to allocate", "unable to allocate", "not enough memory", "outofmemory") || exit != nil && strings.Contains(exit.Error(), "killed"):
		return errors.New("mémoire insuffisante")
	}
	for _, l := range log { // la première erreur est la cause, les suivantes ses effets
		if _, m, ok := strings.Cut(l, " E "); ok {
			m = strings.TrimSpace(strings.Replace(m, "(this warning is normal during memory fitting)", "", 1))
			return errors.New("le moteur s'est arrêté : " + strings.ToValidUTF8(m[:min(len(m), 300)], ""))
		}
	}
	for i := len(log) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(log[i]); s != "" {
			return errors.New("le moteur s'est arrêté : " + s[:min(len(s), 300)])
		}
	}
	return errors.New("le moteur s'est arrêté sans explication")
}

// Stop arrête le moteur et attend sa fin.
func (p *Proc) Stop() {
	interrupt(p.cmd)
	select {
	case <-p.done:
	case <-time.After(8 * time.Second):
		kill(p.cmd)
		<-p.done
	}
}

// PidFile garde la trace du moteur lancé, pour l'arrêter si COLOSSE a été tué net.
var PidFile string

func remember(pid int) {
	switch {
	case PidFile == "":
	case pid == 0:
		_ = os.Remove(PidFile)
	default:
		_ = os.WriteFile(PidFile, []byte(strconv.Itoa(pid)), 0o600)
	}
}

// Reap arrête un moteur resté seul après un arrêt brutal.
func Reap() {
	b, err := os.ReadFile(PidFile)
	if err != nil {
		return
	}
	if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid > 1 && isEngine(pid) {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
	}
	_ = os.Remove(PidFile)
}
