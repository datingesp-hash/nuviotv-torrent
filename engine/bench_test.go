package engine

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
)

func TestArranque(t *testing.T) {
	defer func() { tune = nil }()
	conf := []struct {
		n string
		f func(*torrent.ClientConfig)
	}{{"actual", nil}}
	hs := map[string]string{"sintel": sintel, "bunny": "dd8255ecdc7ca55fb0bbf81323d87062db1f6d1c", "cosmos": "c9e15763f722f23e98a29decdfae341b98d53056"}
	dirs := map[string]string{"sintel": t.TempDir(), "bunny": t.TempDir(), "cosmos": t.TempDir()} // la segunda ronda reutiliza fichas
	for round := 0; round < 2; round++ {
		for _, c := range conf {
			for name, h := range hs {
				tune = c.f
				e, err := New(dirs[name], "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				t0 := time.Now()
				var meta time.Duration
				done := make(chan struct{})
				go func() {
					defer close(done)
					for {
						if x, ok := e.client.Torrent(metainfo.NewHashFromHex(h)); ok {
							select {
							case <-x.GotInfo():
								meta = time.Since(t0)
							case <-time.After(15 * time.Second):
							}
							return
						}
						time.Sleep(time.Millisecond)
					}
				}()
				req, _ := http.NewRequest("GET", "http://"+e.Addr()+"/stream/"+h+"/-1", nil)
				req.Header.Set("Range", "bytes=0-1999999")
				r, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
				var first time.Duration
				if err == nil {
					b := make([]byte, 1)
					io.ReadFull(r.Body, b)
					first = time.Since(t0)
					io.Copy(io.Discard, r.Body)
					r.Body.Close()
				}
				<-done
				t.Logf("%-18s %-7s ficha %.2fs  primer byte %.2fs  2MB %.2fs  %s", c.n, name, meta.Seconds(), first.Seconds(), time.Since(t0).Seconds(), e.Stats(h))
				e.Close()
			}
		}
	}
}
