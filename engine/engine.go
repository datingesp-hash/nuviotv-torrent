// Package engine sirve torrents como vídeo HTTP en 127.0.0.1, dentro de la propia app.
package engine

import (
	"context"
	"fmt"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anacrolix/missinggo/v2/filecache"
	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"golang.org/x/time/rate"
)

const (
	readahead   = 48 << 20 // lo que se adelanta a la reproducción
	metaTimeout = 60 * time.Second
	idleTimeout = 3 * time.Minute // sin lectores, se suelta el torrent y deja de compartir
)

var cacheBytes int64 = 3 << 30 // tope en disco: lo ya visto se va borrando

var defaultTrackers = []string{
	"udp://tracker.opentrackr.org:1337/announce", "udp://open.stealth.si:80/announce",
	"udp://tracker.torrent.eu.org:451/announce", "udp://explodie.org:6969/announce",
}

var tune func(*torrent.ClientConfig) // solo para pruebas

var hashRe = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
var videoExt = map[string]string{".mp4": "video/mp4", ".m4v": "video/mp4", ".mkv": "video/x-matroska",
	".webm": "video/webm", ".avi": "video/x-msvideo", ".mov": "video/quicktime", ".ts": "video/mp2t", ".m2ts": "video/mp2t"}

type entry struct {
	readers int
	last    time.Time
}

type Engine struct {
	client *torrent.Client
	addr   string
	mu     sync.Mutex
	active map[metainfo.Hash]*entry
	meta   string // fichas ya vistas, para reanudar sin volver a pedirlas
	ln     net.Listener
	stop   chan struct{}
}

func New(cacheDir, addr string) (*Engine, error) {
	debug.SetMemoryLimit(256 << 20)
	dir := filepath.Join(cacheDir, "torrent-cache")
	if err := os.RemoveAll(dir); err != nil { // solo es caché de esta carpeta
		return nil, err
	}
	meta := filepath.Join(cacheDir, "torrent-meta")
	if err := os.MkdirAll(meta, 0o700); err != nil {
		return nil, err
	}
	fc, err := filecache.NewCache(dir)
	if err != nil {
		return nil, err
	}
	fc.SetCapacity(cacheBytes)
	capFn := func() (int64, bool) { return cacheBytes, true }
	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = dir
	cfg.DefaultStorage = storage.NewResourcePiecesOpts(fc.AsResourceProvider(), storage.ResourcePiecesOpts{Capacity: &capFn})
	cfg.ListenPort = 0
	cfg.EstablishedConnsPerTorrent = 40
	// Muchas conexiones a la vez: el primer dato llega en ~2 s en vez de ~3,6 s.
	cfg.HalfOpenConnsPerTorrent = 60
	cfg.TotalHalfOpenConns = 120
	cfg.DialRateLimiter = rate.NewLimiter(100, 100)
	cfg.NominalDialTimeout = 5 * time.Second
	cfg.UploadRateLimiter = rate.NewLimiter(256<<10, 512<<10)
	if tune != nil {
		tune(cfg)
	}
	c, err := torrent.NewClient(cfg)
	if err != nil {
		return nil, err
	}
	e := &Engine{client: c, addr: addr, meta: meta, active: map[metainfo.Hash]*entry{}, stop: make(chan struct{})}
	if err := e.Listen(); err != nil {
		c.Close()
		return nil, err
	}
	go e.reap()
	return e, nil
}

// Listen (re)abre el puerto. tvOS puede cerrarlo mientras la app está suspendida.
func (e *Engine) Listen() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ln != nil {
		hc := http.Client{Timeout: 700 * time.Millisecond}
		if r, err := hc.Get("http://" + e.ln.Addr().String() + "/health"); err == nil {
			r.Body.Close()
			return nil
		}
		e.ln.Close()
	}
	ln, err := net.Listen("tcp4", e.addr)
	if err != nil {
		return err
	}
	e.ln, e.addr = ln, ln.Addr().String()
	go (&http.Server{Handler: e, ReadHeaderTimeout: 10 * time.Second}).Serve(ln)
	return nil
}

func (e *Engine) Addr() string { return e.addr }

func (e *Engine) Close() {
	close(e.stop)
	e.ln.Close()
	e.client.Close()
}

func (e *Engine) reap() {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-e.stop:
			return
		case <-t.C:
			e.mu.Lock()
			for h, a := range e.active {
				if a.readers == 0 && time.Since(a.last) > idleTimeout {
					if t, ok := e.client.Torrent(h); ok {
						t.Drop()
					}
					delete(e.active, h)
				}
			}
			e.mu.Unlock()
		}
	}
}

// ServeHTTP atiende /stream/{hash}/{índice}?tr=...&name=...
func (e *Engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/health" {
		w.Write([]byte("ok"))
		return
	}
	p := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(p) != 3 || p[0] != "stream" || !hashRe.MatchString(p[1]) || (r.Method != "GET" && r.Method != "HEAD") {
		http.NotFound(w, r)
		return
	}
	idx, err := strconv.Atoi(p[2])
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := metainfo.NewHashFromHex(strings.ToLower(p[1]))
	trackers := append(append([]string{}, r.URL.Query()["tr"]...), defaultTrackers...)

	e.mu.Lock()
	a := e.active[h]
	if a == nil {
		a = &entry{}
		e.active[h] = a
	}
	a.readers++
	t, isNew := e.client.AddTorrentInfoHash(h)
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		a.readers--
		a.last = time.Now()
		e.mu.Unlock()
	}()
	if isNew {
		tiers := make([][]string, 0, len(trackers))
		for _, x := range trackers {
			tiers = append(tiers, []string{x})
		}
		t.AddTrackers(tiers)
		if b, err := os.ReadFile(filepath.Join(e.meta, h.HexString())); err == nil {
			t.SetInfoBytes(b) // la biblioteca comprueba que coincide con el hash
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), metaTimeout)
	defer cancel()
	select {
	case <-t.GotInfo():
	case <-ctx.Done():
		http.Error(w, "sin fuentes para este torrent", http.StatusGatewayTimeout)
		return
	}
	if isNew {
		os.WriteFile(filepath.Join(e.meta, h.HexString()), t.Metainfo().InfoBytes, 0o600)
	}
	f := pick(t.Files(), idx, r.URL.Query().Get("name"))
	if f == nil {
		http.Error(w, "el torrent no contiene ese vídeo", http.StatusNotFound)
		return
	}
	rd := f.NewReader()
	defer rd.Close()
	rd.SetReadahead(readahead)
	rd.SetResponsive()
	rd.SetContext(r.Context())
	w.Header().Set("Content-Type", contentType(f.Path()))
	http.ServeContent(w, r, "", time.Time{}, rd)
}

func contentType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if v := videoExt[ext]; v != "" {
		return v
	}
	if v := mime.TypeByExtension(ext); v != "" {
		return v
	}
	return "application/octet-stream"
}

func pick(files []*torrent.File, idx int, name string) *torrent.File {
	if idx >= 0 {
		if idx < len(files) {
			return files[idx]
		}
		return nil
	}
	var best *torrent.File
	for _, f := range files {
		if name != "" && path.Base(f.Path()) == path.Base(name) {
			return f
		}
		if videoExt[strings.ToLower(path.Ext(f.Path()))] != "" && (best == nil || f.Length() > best.Length()) {
			best = f
		}
	}
	return best
}

func (e *Engine) Stats(hash string) string {
	t, ok := e.client.Torrent(metainfo.NewHashFromHex(hash))
	if !ok {
		return "inactivo"
	}
	s := t.Stats()
	return fmt.Sprintf("pares=%d semillas=%d", s.ActivePeers, s.ConnectedSeeders)
}
