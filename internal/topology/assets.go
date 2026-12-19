package topology

import (
	"embed"
	"net/http"
)

const Prefix = "/topology/"

//go:embed map.js map.css
var assets embed.FS

// Assets serves the topology assets alongside either desktop or dashboard UI.
func Assets() http.Handler {
	return http.StripPrefix(Prefix, http.FileServerFS(assets))
}
