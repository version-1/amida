package web

import (
	"embed"
	"io/fs"
)

//go:embed dist
var build embed.FS

func Assets() (fs.FS, error) {
	return fs.Sub(build, "dist")
}
