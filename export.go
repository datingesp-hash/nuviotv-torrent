// Envoltorio C para enlazar el motor en la app de Apple TV.
package main

import "C"

import (
	"sync"

	"nuviotorrent/engine"
)

var (
	mu  sync.Mutex
	eng *engine.Engine
)

// NuvioTorrentEnsure arranca el motor o reabre su puerto. Devuelve 0 si está listo.
//
//export NuvioTorrentEnsure
func NuvioTorrentEnsure(cacheDir *C.char) C.int {
	mu.Lock()
	defer mu.Unlock()
	if eng != nil {
		if eng.Listen() != nil {
			return 2
		}
		return 0
	}
	e, err := engine.New(C.GoString(cacheDir), "127.0.0.1:11471")
	if err != nil {
		return 1
	}
	eng = e
	return 0
}

func main() {}
