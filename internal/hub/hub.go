// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

// Package hub trouve les modèles sur Hugging Face et les télécharge : reprise
// après coupure, plusieurs connexions, empreinte SHA-256 vérifiée.
package hub

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zokastech/zokas-colosse/internal/gguf"
	"github.com/zokastech/zokas-colosse/internal/hw"
	"github.com/zokastech/zokas-colosse/internal/plan"
)

type Remote struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	SHA  string `json:"sha"`
}

// Variant est une compression d'un modèle : un ou plusieurs fichiers.
type Variant struct {
	Repo   string   `json:"repo"`
	Commit string   `json:"commit"` // version figée : le même code donne les mêmes octets
	Quant  string   `json:"quant"`
	Files  []Remote `json:"files"`
	Size   int64    `json:"size"`
}

func (v Variant) ID() string { return Slug(path.Base(v.Repo), v.Quant) }

var reSlug = regexp.MustCompile(`[^a-z0-9.]+`)

// Slug nomme un modèle : « Qwen4-35B-A3B-GGUF », « Q4_K_M » → qwen4-35b-a3b-q4-k-m.
func Slug(parts ...string) string {
	s := strings.ToLower(strings.Join(parts, "-"))
	s = strings.ReplaceAll(s, "-gguf-", "-")
	return strings.Trim(reSlug.ReplaceAllString(s, "-"), "-.")
}

type Client struct {
	Base  string // https://huggingface.co
	Token string // facultatif, pour les modèles à accès restreint
	HTTP  *http.Client
	Retry time.Duration // première attente après une coupure
}

func New() *Client {
	base := strings.TrimRight(os.Getenv("HF_ENDPOINT"), "/") // miroir facultatif
	if base == "" {
		base = "https://huggingface.co"
	}
	return &Client{Base: base, Token: os.Getenv("HF_TOKEN"), Retry: time.Second,
		HTTP: &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 60 * time.Second, TLSHandshakeTimeout: 20 * time.Second, MaxIdleConnsPerHost: 16}}}
}

var (
	reRepo  = regexp.MustCompile(`^[A-Za-z0-9][\w.-]{0,95}/[A-Za-z0-9][\w.-]{0,95}$`)
	reSplit = regexp.MustCompile(`-(\d{5})-of-(\d{5})\.gguf$`)
	reQuant = regexp.MustCompile(`(?i)(?:^|[-_./])((?:UD-)?(?:I?Q\d[A-Z0-9_]*|BF16|F16|F32|MXFP4(?:_MOE)?|TQ\d_\d))$`)
)

// Repo lit un nom « auteur/modèle », ou l'adresse de sa page.
func Repo(s string) (string, error) {
	s = strings.TrimSpace(s)
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		if u.Host != "huggingface.co" && u.Host != "hf.co" {
			return "", errors.New("Seuls les modèles de huggingface.co sont acceptés.")
		}
		p := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(p) < 2 {
			return "", errors.New("Adresse de modèle incomplète.")
		}
		s = p[0] + "/" + p[1]
	}
	if !reRepo.MatchString(s) {
		return "", errors.New("Attendu : auteur/modèle, par exemple ggml-org/gpt-oss-20b-GGUF.")
	}
	return s, nil
}

func (c *Client) get(ctx context.Context, u, rng string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "zokas-colosse")
	if c.Token != "" { // Go ne le transmet pas aux autres domaines en cas de redirection
		r.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if rng != "" {
		r.Header.Set("Range", rng)
	}
	res, err := c.HTTP.Do(r)
	if err != nil {
		return nil, fmt.Errorf("Hugging Face ne répond pas : %w", err)
	}
	if res.StatusCode >= 400 {
		res.Body.Close()
		switch res.StatusCode {
		case 401, 403:
			return nil, permanent{"Accès refusé par Hugging Face : ce modèle n'existe pas, ou demande d'accepter ses conditions. Dans ce cas, acceptez-les sur sa page puis relancez avec HF_TOKEN."}
		case 404:
			return nil, permanent{"Modèle introuvable sur Hugging Face."}
		}
		return nil, fmt.Errorf("Hugging Face répond %d", res.StatusCode)
	}
	return res, nil
}

type permanent struct{ msg string }

func (p permanent) Error() string { return p.msg }

func (c *Client) json(ctx context.Context, u string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := c.get(ctx, u, "")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(v)
}

type entry struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	LFS  *struct {
		OID string `json:"oid"`
	} `json:"lfs"`
}

// tree donne la version actuelle d'un dépôt et ses fichiers.
func (c *Client) tree(ctx context.Context, repo string) (string, []entry, error) {
	var info struct {
		SHA string `json:"sha"`
	}
	if err := c.json(ctx, c.Base+"/api/models/"+repo, &info); err != nil {
		return "", nil, err
	}
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(info.SHA) {
		return "", nil, errors.New("Réponse inattendue de Hugging Face.")
	}
	var l []entry
	err := c.json(ctx, c.Base+"/api/models/"+repo+"/tree/"+info.SHA+"?recursive=true", &l)
	return info.SHA, l, err
}

// Vision cherche le complément qui permet à un modèle de lire les images
// (« mmproj »). nil : ce modèle n'en a pas.
func (c *Client) Vision(ctx context.Context, repo string) (*Variant, error) {
	sha, tree, err := c.tree(ctx, repo)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSuffix(strings.ToLower(path.Base(repo)), "-gguf")
	var best *Variant
	top := 0
	for _, f := range tree {
		low := strings.ToLower(path.Base(f.Path))
		if !strings.HasSuffix(low, ".gguf") || !strings.Contains(low, "mmproj") || f.LFS == nil || !safe(f.Path) || reSplit.MatchString(f.Path) {
			continue
		}
		q := ""
		if m := reQuant.FindStringSubmatch(strings.TrimSuffix(f.Path, path.Ext(f.Path))); m != nil {
			q = strings.ToUpper(m[1])
		}
		// Huit bits suffisent ; les versions 32 bits pèsent quatre fois plus pour rien.
		n := map[string]int{"Q8_0": 5, "F16": 4, "BF16": 3, "F32": 1}[q]
		if n == 0 {
			n = 2
		}
		if strings.Contains(low, name) { // un dépôt peut réunir plusieurs modèles
			n += 10
		}
		if n > top {
			top, best = n, &Variant{Repo: repo, Commit: sha, Quant: q, Files: []Remote{{f.Path, f.Size, f.LFS.OID}}, Size: f.Size}
		}
	}
	return best, nil
}

// Media dit si un dépôt contient un modèle d'images, de vidéos ou de son, que le
// moteur de texte ne sait pas lire. Vide : modèle de texte, ou inconnu.
func (c *Client) Media(ctx context.Context, repo string) (string, error) {
	var info struct {
		Task string `json:"pipeline_tag"`
		GGUF struct {
			Arch string `json:"architecture"`
		} `json:"gguf"`
	}
	if err := c.json(ctx, c.Base+"/api/models/"+repo, &info); err != nil {
		return "", err
	}
	_, to, _ := strings.Cut(info.Task, "-to-")
	switch {
	case strings.HasSuffix(to, "video") || slices.Contains([]string{"wan", "ltxv", "hyvid"}, info.GGUF.Arch):
		return "video", nil
	case strings.HasSuffix(to, "image") || slices.Contains([]string{"flux", "sd1", "sd3", "sdxl", "qwen_image", "lumina2"}, info.GGUF.Arch):
		return "image", nil
	case strings.HasSuffix(to, "audio") || strings.HasSuffix(to, "speech"):
		return "son", nil
	}
	return "", nil
}

// Converted cherche les dépôts qui publient ce modèle au format GGUF, les plus
// utilisés d'abord.
func (c *Client) Converted(ctx context.Context, repo string) (out []string) {
	var l []struct {
		ID   string   `json:"id"`
		Tags []string `json:"tags"`
	}
	from := "base_model:quantized:" + repo
	q := url.Values{"filter": {from}, "sort": {"downloads"}, "limit": {"40"}}
	if c.json(ctx, c.Base+"/api/models?"+q.Encode(), &l) != nil {
		return nil // une simple aide : son absence ne change pas la réponse
	}
	for _, x := range l {
		// Le filtre du site n'est pas garanti : l'étiquette est revérifiée ici.
		if len(out) < 3 && reRepo.MatchString(x.ID) && slices.Contains(x.Tags, "gguf") && slices.ContainsFunc(x.Tags, func(t string) bool { return strings.EqualFold(t, from) }) {
			out = append(out, x.ID)
		}
	}
	return out
}

// Pick prend un seul fichier d'un dépôt, dans sa version actuelle.
func (c *Client) Pick(ctx context.Context, repo, file string) (Variant, error) {
	sha, tree, err := c.tree(ctx, repo)
	if err != nil {
		return Variant{}, err
	}
	for _, f := range tree {
		if f.Path == file && f.LFS != nil && safe(f.Path) {
			return Variant{Repo: repo, Commit: sha, Quant: file, Files: []Remote{{f.Path, f.Size, f.LFS.OID}}, Size: f.Size}, nil
		}
	}
	return Variant{}, permanent{fmt.Sprintf("Le fichier %s n'est plus publié dans %s. Mettez COLOSSE à jour.", file, repo)}
}

// Variants liste les compressions d'un dépôt, de la plus légère à la plus lourde.
func (c *Client) Variants(ctx context.Context, repo string) ([]Variant, error) {
	sha, tree, err := c.tree(ctx, repo)
	if err != nil {
		return nil, err
	}
	by := map[string]*Variant{}
	parts := map[string]int{}
	for _, f := range tree {
		base := path.Base(f.Path)
		low := strings.ToLower(base)
		if !strings.HasSuffix(low, ".gguf") || f.LFS == nil || !safe(f.Path) || helper(repo, low) {
			continue
		}
		stem := strings.TrimSuffix(f.Path, path.Ext(f.Path))
		n := 1
		if m := reSplit.FindStringSubmatch(f.Path); m != nil {
			stem = reSplit.ReplaceAllString(f.Path, "")
			n, _ = strconv.Atoi(m[2])
		}
		q := ""
		if m := reQuant.FindStringSubmatch(stem); m != nil {
			q = strings.ToUpper(m[1])
		} else {
			q = path.Base(stem)
		}
		v := by[stem]
		if v == nil {
			v = &Variant{Repo: repo, Commit: sha, Quant: q}
			by[stem], parts[stem] = v, n
		}
		v.Files = append(v.Files, Remote{f.Path, f.Size, f.LFS.OID})
		v.Size += f.Size
	}
	var top int64
	for _, v := range by {
		top = max(top, v.Size)
	}
	best := map[string]string{} // une compression peut paraître deux fois : le modèle est le plus gros
	for k, v := range by {
		if w := best[v.Quant]; w == "" || by[w].Size < v.Size {
			best[v.Quant] = k
		}
	}
	out := []Variant{}
	for k, v := range by {
		// Même très comprimé, un modèle pèse plus du vingtième de sa version complète.
		if len(v.Files) != parts[k] || best[v.Quant] != k || v.Size < top/20 {
			continue // dépôt en cours de publication, ou fichier d'appoint
		}
		slices.SortFunc(v.Files, func(a, b Remote) int { return strings.Compare(a.Path, b.Path) })
		out = append(out, *v)
	}
	slices.SortFunc(out, func(a, b Variant) int {
		if a.Size != b.Size {
			return int(min(max(a.Size-b.Size, -1), 1))
		}
		return strings.Compare(a.Quant, b.Quant)
	})
	return out, nil
}

// helper reconnaît les fichiers d'appoint publiés à côté d'un modèle : lecture
// d'images, accélérateurs (« dflash-Qwen… », « eagle3-gpt… », « mtp-… »). Seuls,
// ils ne savent pas répondre.
func helper(repo, file string) bool {
	for _, p := range []string{"mmproj", "mtp", "dflash", "eagle", "dspark", "draft", "lora", "adapter"} {
		if strings.HasPrefix(file, p) {
			return true
		}
	}
	for _, p := range []string{"imatrix", "draft", "-engram-", "mmproj"} {
		if strings.Contains(file, p) {
			return true
		}
	}
	// Un mot ajouté devant le nom du modèle désigne toujours autre chose que lui.
	name := strings.TrimSuffix(strings.ToLower(path.Base(repo)), "-gguf")
	i := strings.Index(file, name)
	return i > 0 && file[i-1] == '-'
}

func safe(p string) bool {
	return filepath.IsLocal(filepath.FromSlash(p)) && !strings.Contains(p, "\\")
}

func (c *Client) url(v Variant, f Remote) string {
	p := strings.Split(f.Path, "/")
	for i := range p {
		p[i] = url.PathEscape(p[i])
	}
	return c.Base + "/" + v.Repo + "/resolve/" + v.Commit + "/" + strings.Join(p, "/")
}

// Inspect lit seulement l'en-tête du modèle, quelques mégaoctets, pour décider
// avant de télécharger des dizaines de gigaoctets.
func (c *Client) Inspect(ctx context.Context, v Variant) (gguf.Info, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	fs := make([]*gguf.File, len(v.Files))
	errs := make([]error, len(v.Files))
	var wg sync.WaitGroup
	gate := make(chan struct{}, 6)
	for i, f := range v.Files {
		wg.Go(func() {
			gate <- struct{}{}
			defer func() { <-gate }()
			res, err := c.get(ctx, c.url(v, f), "")
			if err != nil {
				errs[i] = err
				return
			}
			defer res.Body.Close() // la suite du fichier n'est pas lue
			fs[i], errs[i] = gguf.Parse(io.LimitReader(res.Body, 512<<20), f.Size)
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return gguf.Info{}, err
	}
	return gguf.Summarize(fs, v.Size), nil
}

// ---- Téléchargement ----

const (
	Block = 16 << 20
	lanes = 6
)

// Progress suit un téléchargement.
type Progress struct {
	Done  atomic.Int64
	Total int64
	Phase atomic.Value // "telechargement", "verification"
}

// Have compte ce qui est déjà sur le disque, morceaux inachevés compris.
func Have(dir string, v Variant) (n int64) {
	for _, f := range v.Files {
		p := filepath.Join(dir, path.Base(f.Path))
		if st, err := os.Stat(p); err == nil && st.Size() == f.Size {
			n += f.Size
			continue
		}
		if b, err := os.ReadFile(p + ".etat"); err == nil && len(b) == blocks(f.Size) {
			for i, x := range b {
				if x == 1 {
					n += blockLen(i, f.Size)
				}
			}
		}
	}
	return n
}

func blocks(size int64) int { return int((size + Block - 1) / Block) }
func blockLen(i int, size int64) int64 {
	return min(Block, size-int64(i)*Block)
}

// Download place les fichiers du modèle dans dir. Interrompu, il reprend où il en
// était. Un fichier ne prend son nom définitif qu'une fois son empreinte vérifiée.
func (c *Client) Download(ctx context.Context, v Variant, dir string, p *Progress) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	p.Total = v.Size
	have := Have(dir, v)
	p.Done.Store(have)
	if left := v.Size - have; left > 0 && hw.Free(dir) < left+plan.Reserve {
		return permanent{fmt.Sprintf("Place insuffisante : il faut %s libres (%s à télécharger et %s de réserve), il y a %s.", plan.GB(left+plan.Reserve), plan.GB(left), plan.GB(plan.Reserve), plan.GB(hw.Free(dir)))}
	}
	for _, f := range v.Files {
		if err := c.file(ctx, v, f, filepath.Join(dir, path.Base(f.Path)), p); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) file(ctx context.Context, v Variant, f Remote, dst string, p *Progress) error {
	if st, err := os.Stat(dst); err == nil && st.Size() == f.Size {
		return nil
	}
	p.Phase.Store("telechargement")
	part, mark := dst+".part", dst+".etat"
	state, err := os.ReadFile(mark)
	if st, e := os.Stat(part); err != nil || e != nil || st.Size() != f.Size || len(state) != blocks(f.Size) {
		state = make([]byte, blocks(f.Size))
	}
	out, err := os.OpenFile(part, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	if err := out.Truncate(f.Size); err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var mu sync.Mutex
	next := 0
	take := func() int {
		mu.Lock()
		defer mu.Unlock()
		for ; next < len(state); next++ {
			if state[next] == 0 {
				next++
				return next - 1
			}
		}
		return -1
	}
	done := func(i int) error {
		// Les octets sont sur le disque avant d'être déclarés reçus.
		mu.Lock()
		defer mu.Unlock()
		state[i] = 1
		return write(mark, state)
	}
	var wg sync.WaitGroup
	for range lanes {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := take()
				if i < 0 {
					return
				}
				if err := c.block(ctx, c.url(v, f), out, i, f.Size, p); err != nil {
					cancel(err)
					return
				}
				if err := done(i); err != nil {
					cancel(err)
					return
				}
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	p.Phase.Store("verification")
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.CopyBuffer(h, ctxReader{ctx, out}, make([]byte, 4<<20)); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != f.SHA {
		out.Close()
		_ = os.Remove(part)
		_ = os.Remove(mark)
		p.Done.Add(-f.Size)
		return errors.New("Fichier abîmé pendant le téléchargement : son empreinte ne correspond pas. Il a été retiré, relancez le téléchargement.")
	}
	if err := errors.Join(out.Sync(), out.Close()); err != nil {
		return err
	}
	if err := Rename(part, dst); err != nil {
		return err
	}
	_ = os.Remove(mark)
	return nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (r ctxReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(b)
}

func (c *Client) block(ctx context.Context, u string, out *os.File, i int, size int64, p *Progress) error {
	at, n := int64(i)*Block, blockLen(i, size)
	buf := make([]byte, n)
	wait := c.Retry
	for try := 0; ; try++ {
		err := func() error {
			// Une connexion muette est abandonnée, une connexion lente ne l'est pas.
			ctx, stop := context.WithCancelCause(ctx)
			defer stop(nil)
			dog := time.AfterFunc(60*time.Second, func() { stop(errors.New("connexion muette")) })
			defer dog.Stop()
			res, err := c.get(ctx, u, fmt.Sprintf("bytes=%d-%d", at, at+n-1))
			if err != nil {
				return err
			}
			defer res.Body.Close()
			if res.StatusCode != 206 {
				return fmt.Errorf("reprise refusée par le serveur (%d)", res.StatusCode)
			}
			var got int64
			for got < n {
				k, err := res.Body.Read(buf[got:])
				got += int64(k)
				p.Done.Add(int64(k))
				dog.Reset(60 * time.Second)
				if err != nil && got < n {
					p.Done.Add(-got)
					return err
				}
			}
			_, err = out.WriteAt(buf, at)
			if err == nil {
				err = out.Sync()
			}
			if err != nil {
				p.Done.Add(-got)
				return permanent{"Écriture impossible : " + err.Error()}
			}
			return nil
		}()
		if err == nil {
			return nil
		}
		var stop permanent
		if ctx.Err() != nil || errors.As(err, &stop) || try >= 8 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		wait = min(2*wait, 30*time.Second)
	}
}

// write remplace un petit fichier sans jamais en laisser une moitié.
func write(name string, b []byte) error {
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return Rename(tmp, name)
}

// Rename insiste un peu : Windows refuse de remplacer un fichier qu'un autre
// programme lit, le nôtre ou un antivirus.
func Rename(from, to string) error {
	var err error
	for i := range 60 {
		if err = os.Rename(from, to); err == nil || runtime.GOOS != "windows" || errors.Is(err, os.ErrNotExist) {
			return err
		}
		time.Sleep(time.Duration(min(i+1, 10)) * 5 * time.Millisecond)
	}
	return err
}

// WriteJSON enregistre v de la même façon.
func WriteJSON(name string, v any) error {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetIndent("", "  ")
	if err := e.Encode(v); err != nil {
		return err
	}
	return write(name, b.Bytes())
}
