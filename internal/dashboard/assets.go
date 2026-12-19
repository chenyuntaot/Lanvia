package dashboard

import (
	"bytes"
	"embed"
	"html/template"
	"io/fs"
	"net/http"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

//go:embed ui
var assets embed.FS

var page = template.Must(template.ParseFS(assets, "ui/index.html"))

// Mount serves the bundled HTTPS dashboard assets.
func Mount(mux *http.ServeMux, base, publicURL string) {
	root, err := fs.Sub(assets, "ui")
	if err != nil {
		panic(err)
	}
	files := http.StripPrefix(base+"/", http.FileServerFS(root))
	for _, path := range []string{"/app.js", "/login.js", "/app.css", "/lanvia-icon.png"} {
		mux.Handle("GET "+base+path, files)
	}
	source, err := fs.ReadFile(root, "guide.md")
	if err != nil {
		panic(err)
	}
	// Use the configured public URL, never the request host or proxy headers.
	// Quote substitutions inside shell commands as single arguments.
	shellURL := "'" + strings.ReplaceAll(publicURL, "'", "'\"'\"'") + "'"
	guide := []byte(strings.NewReplacer(
		`"${LANVIA_SERVER_URL:?请设置 LANVIA_SERVER_URL}"`, shellURL,
		"`$LANVIA_SERVER_URL`", "`"+publicURL+"`",
	).Replace(string(source)))
	var rendered, index bytes.Buffer
	markdown := goldmark.New(goldmark.WithExtensions(extension.Table))
	if err := markdown.Convert(guide, &rendered); err != nil {
		panic(err)
	}
	// The bundled Markdown is rendered with Goldmark's safe defaults for raw HTML and links.
	if err := page.Execute(&index, struct {
		Guide     template.HTML
		PublicURL string
	}{template.HTML(rendered.String()), publicURL}); err != nil {
		panic(err)
	}
	mux.HandleFunc("GET "+base+"/{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index.Bytes())
	})
	mux.HandleFunc("GET "+base+"/guide.md", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write(guide)
	})
}

func Login(w http.ResponseWriter) {
	data, err := assets.ReadFile("ui/login.html")
	if err != nil {
		http.Error(w, "Login page unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func Headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; form-action 'none'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}
