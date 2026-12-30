package engine

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"testing"
	"time"
)

const sintel = "08ada5a7a6183aae1e09d831df6748d566095a10"

func get(t *testing.T, url, rng string) (*http.Response, []byte) {
	req, _ := http.NewRequest("GET", url, nil)
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	c := http.Client{Timeout: 45 * time.Second}
	r, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return r, b
}

func TestSintel(t *testing.T) {
	e, err := New(t.TempDir(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	base := "http://" + e.Addr()
	t0 := time.Now()
	r, b := get(t, base+"/stream/"+sintel+"/-1", "bytes=0-1999999")
	if r.StatusCode != 206 || len(b) != 2000000 || string(b[4:8]) != "ftyp" || r.Header.Get("Content-Type") != "video/mp4" {
		t.Fatalf("inicio: %d %d %s", r.StatusCode, len(b), r.Header.Get("Content-Type"))
	}
	t.Logf("primeros 2 MB en %.1fs, %s, %s", time.Since(t0).Seconds(), r.Header.Get("Content-Range"), e.Stats(sintel))
	t0 = time.Now()
	r, b = get(t, base+"/stream/"+sintel+"/5", "bytes=120000000-121999999")
	if r.StatusCode != 206 || len(b) != 2000000 {
		t.Fatalf("salto: %d %d", r.StatusCode, len(b))
	}
	t.Logf("salto al final en %.1fs sha=%x", time.Since(t0).Seconds(), sha256.Sum256(b))
	if r, _ := get(t, base+"/stream/"+sintel+"/999", ""); r.StatusCode != 404 {
		t.Fatal("índice inexistente")
	}
	if r, _ := get(t, base+"/stream/../x/0", ""); r.StatusCode != 404 {
		t.Fatal("hash inválido")
	}
	e.ln.Close() // simula la suspensión de tvOS
	if err := e.Listen(); err != nil {
		t.Fatal(err)
	}
	if r, _ := get(t, "http://"+e.Addr()+"/stream/"+sintel+"/-1", "bytes=0-99"); r.StatusCode != 206 {
		t.Fatal("no se recupera tras suspender")
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	fmt.Printf("memoria: %d MB en uso, %d MB reservados\n", m.HeapInuse>>20, m.Sys>>20)
}
