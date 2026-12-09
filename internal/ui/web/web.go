// Package web is the WaaS UI's frontend, built from ui/ into dist (make ui)
// and embedded in the binary.
package web

import (
	"embed"
	"io/fs"
)

// dist holds the built frontend; only .keep until make ui runs.
//
//go:embed all:dist
var dist embed.FS

// FS is the built frontend: index.html and assets/.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // dist is embedded, so it is always there
	}
	return sub
}
