// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

// ZOKAS COLOSSE fait tourner un grand modèle d'IA sur une petite machine.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/zokastech/zokas-colosse/internal/engine"
	"github.com/zokastech/zokas-colosse/internal/plan"
	"github.com/zokastech/zokas-colosse/internal/server"
)

var version = "dev"

const usage = `ZOKAS COLOSSE : un grand modèle d'IA sur une petite machine.

  colosse                      ouvre l'interface (http://127.0.0.1:17900)
  colosse serve --no-open      la même chose, sans ouvrir le navigateur
  colosse chat [modèle]        discute avec un modèle dans le terminal
  colosse machine              décrit cette machine et mesure son disque
  colosse conseil              cherche le meilleur modèle pour cette machine
  colosse version

Réglages, par variables d'environnement :
  COLOSSE_DIR       dossier de données
  COLOSSE_MODELS    dossier des modèles, par exemple sur un disque externe
  COLOSSE_ADDR      adresse d'écoute (127.0.0.1:17900)
  COLOSSE_KEY       clé exigée des applications ; obligatoire hors de cette machine
  COLOSSE_HOSTS     noms d'hôte acceptés, séparés par des virgules
  COLOSSE_IDLE      temps avant de libérer la mémoire (15m)
  COLOSSE_ENGINE    votre propre llama-server
  COLOSSE_STUDIO    votre propre sd-server, pour les images et les vidéos
  HF_ENDPOINT       miroir de Hugging Face
  HF_TOKEN          jeton Hugging Face, pour les modèles à accès restreint
`

func main() {
	server.Version = version
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Erreur :", err)
		os.Exit(1)
	}
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func open() (*server.Manager, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	dir := env("COLOSSE_DIR", filepath.Join(base, "zokas-colosse"))
	m, err := server.NewManager(dir, env("COLOSSE_MODELS", filepath.Join(dir, "modeles")), slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		return nil, err
	}
	engine.PidFile = filepath.Join(dir, "moteur.pid")
	if m.Idle, err = time.ParseDuration(env("COLOSSE_IDLE", "15m")); err != nil || m.Idle < time.Second {
		return nil, errors.New("COLOSSE_IDLE : durée attendue, par exemple 15m")
	}
	return m, nil
}

func run(args []string) error {
	cmd := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	stop := []os.Signal{syscall.SIGTERM}
	if cmd != "chat" { // là, Ctrl+C arrête d'abord la réponse
		stop = append(stop, os.Interrupt)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), stop...)
	defer cancel()
	switch cmd {
	case "serve":
		return serve(ctx, len(args) == 0 || args[0] != "--no-open")
	case "chat":
		return talk(ctx, strings.Join(args, " "))
	case "machine":
		m, err := open()
		if err != nil {
			return err
		}
		v, err := m.Measure(ctx)
		if err != nil {
			fmt.Println("Disque non mesuré :", err)
		}
		h := m.Machine()
		fmt.Printf("%s, %d cœurs\nMémoire : %d Go, dont %d pour un modèle\nDisque : %s libres, lecture %.1f Go/s\n", h.Chip, h.CPUs, (h.RAM+1<<29)>>30, (plan.Budget(h)+1<<29)>>30, plan.GB(h.DiskFree), v/1e9)
		return nil
	case "conseil":
		m, err := open()
		if err != nil {
			return err
		}
		o, err := m.Recommend(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("%s, version %s : %s à télécharger.\n%s\n", o.Repo, o.Quant, plan.GB(o.Size), o.Plan.Text)
		if o.Plan.MinSpeed > 0 {
			fmt.Printf("Au moins %.1f jetons par seconde, d'après la vitesse du disque.\n", o.Plan.MinSpeed)
		}
		return nil
	case "version":
		fmt.Printf("colosse %s %s/%s\n", version, runtime.GOOS, runtime.GOARCH)
		return nil
	case "help", "aide":
		fmt.Print(usage)
		return nil
	}
	fmt.Print(usage)
	return fmt.Errorf("commande inconnue : %s", cmd)
}

func serve(ctx context.Context, browse bool) error {
	addr, key := env("COLOSSE_ADDR", "127.0.0.1:17900"), os.Getenv("COLOSSE_KEY")
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) && len(key) < 20 {
		return errors.New("COLOSSE écoute hors de cette machine : définissez COLOSSE_KEY, 20 caractères au moins")
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("COLOSSE tourne peut-être déjà : %w", err)
	}
	m, err := open()
	if err != nil {
		return err
	}
	engine.Reap()
	art, err := server.NewStudio(m)
	if err != nil {
		return err
	}
	m.Start()
	art.Start()
	s := &server.Server{M: m, Art: art, Key: key, Beat: 10 * time.Second}
	for h := range strings.SplitSeq(os.Getenv("COLOSSE_HOSTS"), ",") {
		if h = strings.TrimSpace(h); h != "" {
			s.Hosts = append(s.Hosts, h)
		}
	}
	h := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	end := make(chan error, 1)
	go func() { end <- h.Serve(l) }()
	u := "http://" + l.Addr().String()
	fmt.Println("ZOKAS COLOSSE", version, "sur", u)
	if browse {
		show(u)
	}
	select {
	case err = <-end:
	case <-ctx.Done():
	}
	c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = h.Shutdown(c)
	_ = h.Close()
	m.Close()
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

func show(u string) {
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("open", u).Start()
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	default:
		_ = exec.Command("xdg-open", u).Start()
	}
}
