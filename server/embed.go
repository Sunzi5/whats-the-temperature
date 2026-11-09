// Package wtt holds the embedded frontend.
package wtt

import (
	"embed"
	"io/fs"
)

//go:embed web
var embedded embed.FS

// Web returns the frontend files rooted at the web directory.
func Web() fs.FS {
	sub, err := fs.Sub(embedded, "web")
	if err != nil {
		panic(err)
	}
	return sub
}
