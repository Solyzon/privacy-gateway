// Package vision lit les images et les PDF par le lecteur macOS embarqué, sans rien envoyer hors du poste.
package vision

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/mask"
)

const (
	idleAfter   = 10 * time.Minute
	warmTimeout = 10 * time.Minute
	readyWait   = 15 * time.Second
	readTimeout = 15 * time.Second
	pdfTimeout  = 45 * time.Second
	pauseAfter  = 3
	pause       = 10 * time.Minute
)

var (
	ErrUnavailable = errors.New("no image reader here")
	errTimeout     = errors.New("image reader too slow")
)

// Box désigne un passage d'un texte rendu par Read, en caractères Unicode, et le repère écrit à sa place.
type Box struct {
	Text  int    `json:"text"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Label string `json:"label"`
}

// Choice est ce que choose demande de cacher : des passages, et de flouter : les visages de la page des textes désignés.
type Choice struct {
	Boxes []Box
	Faces []int
}

// Text est un texte lu. Exact dit qu'il vient du fichier même (texte d'un PDF, code-barres) et non d'une reconnaissance de caractères.
type Text struct {
	Value string
	Exact bool
	Cells []mask.Cell
	// Page et Width, Height situent les cases : la page à partir de zéro, et sa taille en pixels.
	Page          int
	Width, Height float64
}

type request struct {
	Op    string `json:"op"`
	Data  string `json:"data,omitempty"`
	PDF   bool   `json:"pdf,omitempty"`
	Boxes []Box  `json:"boxes,omitempty"`
	Text  *int   `json:"text,omitempty"`

	Texts []string `json:"texts,omitempty"`
}

type answer struct {
	Texts []string `json:"texts"`
	Exact []bool   `json:"exact"`
	// Cells donne pour chaque texte ses morceaux : début, longueur, gauche, haut, largeur, hauteur.
	Cells [][][6]int `json:"cells"`
	// Pages donne pour chaque texte sa page, et la largeur et la hauteur de l'image lue.
	Pages [][3]int `json:"pages"`
	Data  string   `json:"data"`
	Media string   `json:"media"`
	Error string   `json:"error"`

	People []mask.Person `json:"people"`
}

// Reader garde un seul processus, chargé tant que Touch signale de l'activité et arrêté après dix minutes de silence.
type Reader struct {
	dir  string
	used atomic.Int64

	// loaded, resume et patience se lisent sans attendre une préparation en cours. patience est l'heure où les images cessent d'attendre le chargement.
	loaded   atomic.Bool
	resume   atomic.Int64
	patience atomic.Int64

	mu       sync.Mutex
	failures int
	cmd      *exec.Cmd
	in       io.WriteCloser
	out      *bufio.Reader
	idle     *time.Timer
}

func New(home string) *Reader { return &Reader{dir: filepath.Join(home, "vision")} }

// Shared pose le lecteur des tests toujours au même endroit : macOS prépare son modèle une fois par emplacement.
func Shared() *Reader { return New(filepath.Join(os.TempDir(), "privacy-gateway-tests")) }

// Beside rend un lecteur pour une commande lancée à côté de la passerelle : le sien s'il est déjà posé, sinon un autre dossier, puisque poser une version efface l'ancienne.
func Beside(home string) *Reader {
	r := New(home)
	if path, _, err := r.program(); err == nil {
		if _, err := os.Stat(path); err == nil {
			return r
		}
	}
	return New(filepath.Join(os.TempDir(), "privacy-gateway-replay"))
}

func (r *Reader) Available() bool { return len(packed) > 0 }

// Warm fait préparer par macOS son modèle de lecture, 30 s ou plus à la première exécution du lecteur et 0,2 s ensuite.
func (r *Reader) Warm() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.prepare()
}

// Touch signale de l'activité sans jamais attendre : il charge le lecteur s'il dort, pour que la première image parte aussi vite que les autres.
func (r *Reader) Touch() {
	r.used.Store(time.Now().UnixNano())
	if !r.Available() || !r.mu.TryLock() {
		return
	}
	if r.loaded.Load() || r.paused() {
		r.mu.Unlock()
		return
	}
	go func() {
		defer r.mu.Unlock()
		r.prepare()
	}()
}

// rest arrête le lecteur si rien n'est arrivé depuis idleAfter, sinon attend le reste du délai.
func (r *Reader) rest() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd == nil {
		return
	}
	if left := idleAfter - time.Since(time.Unix(0, r.used.Load())); left > 0 {
		r.idle.Reset(left)
		return
	}
	r.stop()
}

func (r *Reader) prepare() error {
	if r.loaded.Load() {
		return nil
	}
	_, err := r.ask(request{Op: "warm"}, warmTimeout)
	r.loaded.Store(err == nil)
	return err
}

func (r *Reader) paused() bool { return time.Now().UnixNano() < r.resume.Load() }

// Ready dit qu'une image serait lue sans attendre.
func (r *Reader) Ready() bool { return r.loaded.Load() && !r.paused() }

// settle attend un peu un lecteur qui se charge. macOS recompile parfois son modèle pendant une minute ou plus : la requête n'attend pas jusque-là, et la préparation continue sans elle. Le délai est commun à toutes les images d'un même chargement.
func (r *Reader) settle(wait time.Duration) bool {
	for ; !r.loaded.Load(); time.Sleep(20 * time.Millisecond) {
		r.patience.CompareAndSwap(0, time.Now().Add(wait).UnixNano())
		if r.Touch(); r.paused() || time.Now().UnixNano() > r.patience.Load() {
			return false
		}
	}
	r.patience.Store(0)
	return true
}

// Prepare fait préparer par macOS le modèle d'un lecteur que ce poste n'a encore jamais lancé, puis l'arrête.
func (r *Reader) Prepare(limit time.Duration) error {
	if !r.Available() {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	path, _, err := r.program()
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	defer r.stop()
	_, err = r.ask(request{Op: "warm"}, limit)
	return err
}

// Redact lit un fichier, demande à choose les passages à cacher, relit chacun à part pour que label le confirme et donne ce qui s'écrit à sa place (vide pour le laisser), floute les visages demandés, et rend le fichier noirci, vide quand rien n'est à cacher.
func (r *Reader) Redact(data string, pdf bool, choose func([]Text) Choice, label func(box Box, again string) string) (out, media string, err error) {
	if !r.Available() || !r.settle(readyWait) {
		return "", "", ErrUnavailable
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	timeout := readTimeout
	if pdf {
		timeout = pdfTimeout
	}
	read, err := r.ask(request{Op: "read", Data: data, PDF: pdf}, timeout)
	if err != nil {
		return "", "", err
	}
	texts := make([]Text, len(read.Texts))
	for i, t := range read.Texts {
		texts[i] = Text{Value: t, Exact: i < len(read.Exact) && read.Exact[i]}
		if i < len(read.Cells) {
			texts[i].Cells = cells(t, read.Cells[i])
		}
		if i < len(read.Pages) {
			p := read.Pages[i]
			texts[i].Page, texts[i].Width, texts[i].Height = p[0], float64(p[1]), float64(p[2])
		}
	}
	choice := choose(texts)
	boxes, faces, next := choice.Boxes, []Box(nil), len(texts)
	for _, text := range choice.Faces {
		found, err := r.ask(request{Op: "faces", Text: &text}, timeout)
		if err != nil {
			return "", "", err
		}
		for range found.Texts {
			faces = append(faces, Box{Text: next})
			next++
		}
	}
	if len(boxes)+len(faces) == 0 {
		return "", "", nil
	}
	var again answer
	if len(boxes) > 0 {
		if again, err = r.ask(request{Op: "reread", Boxes: boxes}, timeout); err != nil {
			return "", "", err
		}
	}
	var kept []Box
	for i, box := range boxes {
		if i < len(again.Texts) {
			if box.Label = label(box, again.Texts[i]); box.Label != "" {
				kept = append(kept, box)
			}
		}
	}
	if boxes = append(kept, faces...); len(boxes) == 0 {
		return "", "", nil
	}
	drawn, err := r.ask(request{Op: "redact", Boxes: boxes}, timeout)
	return drawn.Data, drawn.Media, err
}

// cells place chaque morceau dans le texte en octets, le lecteur comptant en caractères.
func cells(text string, read [][6]int) []mask.Cell {
	if len(read) == 0 {
		return nil
	}
	var at []int
	for i := range text {
		at = append(at, i)
	}
	at = append(at, len(text))
	out := make([]mask.Cell, 0, len(read))
	for _, c := range read {
		if c[0] >= 0 && c[1] > 0 && c[0]+c[1] < len(at) {
			out = append(out, mask.Cell{Passage: mask.Passage{Start: at[c[0]], End: at[c[0]+c[1]]}, X: float64(c[2]), Y: float64(c[3]), W: float64(c[4]), H: float64(c[5])})
		}
	}
	return out
}

// People reconnaît les noms de personnes par le modèle de macOS, seulement si le lecteur est déjà chargé : rien n'attend cette réponse.
func (r *Reader) People(lines []string) []mask.Person {
	if !r.loaded.Load() {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	a, err := r.ask(request{Op: "people", Texts: lines}, readTimeout)
	if err != nil {
		return nil
	}
	return a.People
}

func (r *Reader) ask(q request, timeout time.Duration) (answer, error) {
	if !r.Available() || r.paused() {
		return answer{}, ErrUnavailable
	}
	release, mine := readAlone(timeout)
	defer release()
	if !mine {
		return answer{}, ErrUnavailable
	}
	a, err := r.exchange(q, timeout)
	died := err != nil && !errors.Is(err, errTimeout)
	if died && (q.Op == "warm" || q.Op == "read") {
		r.stop()
		a, err = r.exchange(q, timeout)
	}
	if err == nil {
		r.failures = 0
		if a.Error != "" {
			return answer{}, errors.New(a.Error)
		}
		return a, nil
	}
	r.stop()
	// Deux arrêts sur la même image n'accusent qu'elle : c'est la préparation suivante qui dit si le lecteur marche.
	if q.Op == "read" && died && !errors.Is(err, errTimeout) {
		return answer{}, err
	}
	if r.failures++; r.failures >= pauseAfter {
		r.failures = 0
		r.resume.Store(time.Now().Add(pause).UnixNano())
	}
	return answer{}, err
}

func (r *Reader) exchange(q request, timeout time.Duration) (answer, error) {
	if r.cmd == nil {
		if err := r.start(); err != nil {
			return answer{}, err
		}
	}
	r.idle.Stop()
	line, err := json.Marshal(q)
	if err != nil {
		return answer{}, err
	}
	process := r.cmd.Process
	killer := time.AfterFunc(timeout, func() { process.Kill() })
	defer killer.Stop()
	if _, err := r.in.Write(append(line, '\n')); err != nil {
		return answer{}, err
	}
	raw, err := r.out.ReadBytes('\n')
	if err != nil {
		if !killer.Stop() {
			return answer{}, errTimeout
		}
		return answer{}, err
	}
	r.used.Store(time.Now().UnixNano())
	r.idle.Reset(idleAfter)
	var a answer
	return a, json.Unmarshal(raw, &a)
}

// readAlone réserve la lecture à un seul lecteur du poste à la fois, chargement compris : macOS fait échouer deux lectures simultanées, même de programmes différents (ancienne et nouvelle passerelle d'une mise à jour, essais).
func readAlone(wait time.Duration) (release func(), mine bool) {
	release = func() {}
	dir, err := os.UserCacheDir()
	if err != nil {
		return release, true
	}
	lock, err := os.OpenFile(filepath.Join(dir, "privacy-gateway-reader.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return release, true
	}
	for end := time.Now().Add(wait); syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			lock.Close()
			return release, false
		}
	}
	return func() { lock.Close() }, true
}

func (r *Reader) start() error {
	path, err := r.install()
	if err != nil {
		return err
	}
	cmd := exec.Command(path)
	cmd.Stderr = os.Stderr
	cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "TMPDIR=" + os.Getenv("TMPDIR")}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	r.cmd, r.in, r.out = cmd, in, bufio.NewReaderSize(out, 1<<20)
	r.idle = time.AfterFunc(idleAfter, r.rest)
	return nil
}

func (r *Reader) stop() {
	if r.cmd == nil {
		return
	}
	r.loaded.Store(false)
	r.idle.Stop()
	r.in.Close()
	r.cmd.Process.Kill()
	r.cmd.Wait()
	r.cmd = nil
}

func (r *Reader) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stop()
}

// program rend le lecteur et son emplacement, nommé par l'empreinte de son contenu : macOS garde alors le modèle préparé d'une version de la passerelle à l'autre.
func (r *Reader) program() (path string, content []byte, err error) {
	zipped, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return "", nil, err
	}
	content, err = io.ReadAll(zipped)
	sum := sha256.Sum256(content)
	return filepath.Join(r.dir, "reader-"+hex.EncodeToString(sum[:6])), content, err
}

func (r *Reader) install() (string, error) {
	path, program, err := r.program()
	if err != nil {
		return "", err
	}
	if held, err := os.ReadFile(path); err == nil && bytes.Equal(held, program) {
		return path, nil
	}
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(r.dir, "new-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(program); err != nil {
		return "", err
	}
	if err := errors.Join(tmp.Chmod(0o700), tmp.Close(), os.Rename(tmp.Name(), path)); err != nil {
		return "", err
	}
	old, _ := filepath.Glob(filepath.Join(r.dir, "reader-*"))
	for _, p := range old {
		if p != path {
			os.Remove(p)
		}
	}
	return path, nil
}
