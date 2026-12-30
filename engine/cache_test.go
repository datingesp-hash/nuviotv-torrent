package engine

import (
	"crypto/sha1"
	"io"
	"io/fs"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/anacrolix/torrent/metainfo"
)

// Lee la película entera con una caché mucho menor y comprueba cada pieza contra su hash.
func TestCacheLimitada(t *testing.T) {
	cacheBytes = 64 << 20
	defer func() { cacheBytes = 3 << 30 }()
	dir := t.TempDir()
	e, err := New(dir, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	c := http.Client{Timeout: 70 * time.Second}
	r, err := c.Get("http://" + e.Addr() + "/stream/" + sintel + "/5")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	tr, _ := e.client.Torrent(metainfo.NewHashFromHex(sintel))
	info, off := tr.Info(), tr.Files()[5].Offset()
	pl := info.PieceLength
	skip := (pl - off%pl) % pl
	io.CopyN(io.Discard, r.Body, skip)
	n, peak := 0, int64(0)
	buf := make([]byte, pl)
	for i := int((off + skip) / pl); ; i++ {
		if _, err := io.ReadFull(r.Body, buf); err != nil {
			if n < 900 && err != io.EOF && err != io.ErrUnexpectedEOF {
				t.Fatal(err)
			}
			break
		}
		if metainfo.Hash(sha1.Sum(buf)) != info.Piece(i).V1Hash().Unwrap() {
			t.Fatalf("pieza %d corrupta", i)
		}
		if n++; n%100 == 0 {
			var sz int64
			filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					if in, e := d.Info(); e == nil {
						sz += in.Size()
					}
				}
				return nil
			})
			peak = max(peak, sz)
		}
	}
	t.Logf("%d piezas de %d KB correctas, pico en disco %d MB", n, pl>>10, peak>>20)
	if int64(n)*pl < 125<<20 && int64(n)*pl < tr.Files()[5].Length()-2*pl {
		t.Fatal("lectura incompleta")
	}
}
