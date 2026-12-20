// Package spa embeds the built web UI and serves it.
package spa

import (
	"embed"
	"net/http"

	handlers "github.com/go-bumbu/http/handlers/spa"
)

//go:embed files/ui/*
var UIFiles embed.FS

func App(path string) (http.Handler, error) {
	return handlers.NewSpaHAndler(
		UIFiles,
		"files/ui",
		path,
	)
}
