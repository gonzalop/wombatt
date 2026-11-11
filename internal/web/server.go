// Package web provides an HTTP server for battery/inverter status pages and Prometheus metrics.
package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"wombatt/internal/common"
)

//go:embed static
var staticFiles embed.FS

var staticHandler = func() http.Handler {
	fsys, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err) // "static" is embedded above, so this can't fail.
	}
	return http.FileServer(http.FS(fsys))
}()

var metricNameSanitizer = regexp.MustCompile(`[^a-zA-Z0-9_]`)

type page map[string]any

// Server serves battery and inverter status pages and Prometheus metrics over HTTP.
type Server struct {
	root string

	pages     map[string]page
	rawPages  map[string]map[string]any
	pagesLock sync.RWMutex

	address string
	server  *http.Server
}

// NewServer creates a new HTTP Server listening on address and serving data under root.
func NewServer(address string, root string) *Server {
	p := make(map[string]page)
	rp := make(map[string]map[string]any)
	if root == "" {
		root = "/"
	} else if root[len(root)-1] != '/' {
		root = root + "/"
	}
	return &Server{
		pages:    p,
		rawPages: rp,
		root:     root,
		address:  address,
		server: &http.Server{
			ReadTimeout:  5 * time.Second,
			WriteTimeout: 10 * time.Second,
			IdleTimeout:  120 * time.Second,
		},
	}
}

// Start binds the TCP listener and begins serving HTTP requests in the background.
func (ls *Server) Start() error {
	ln, err := net.Listen("tcp", ls.address)
	if err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.Handle("/", ls)
	mux.HandleFunc("/metrics", ls.ServeMetrics)

	// Add security headers to all requests
	ls.server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		mux.ServeHTTP(w, r)
	})

	go func() {
		slog.Info("web server listening", "address", ln.Addr())
		if err := ls.server.Serve(ln); err != nil && err != http.ErrServerClosed {
			slog.Error("error calling TCP Serve", "error", err)
		}
	}()
	return nil
}

// Shutdown gracefully shuts down the HTTP server.
func (ls *Server) Shutdown(ctx context.Context) error {
	return ls.server.Shutdown(ctx)
}

// Publish updates the published page and metric values for name, or removes it if data is nil.
func (ls *Server) Publish(name string, data any) {
	name = ls.root + name
	if data == nil {
		ls.pagesLock.Lock()
		delete(ls.pages, name)
		delete(ls.rawPages, name)
		ls.pagesLock.Unlock()
		return
	}
	config := make(map[string]any)
	rawConfig := make(map[string]any)
	f := func(info map[string]string, value any) {
		unit := info["unit"]
		config[info["name"]] = fmt.Sprintf("%v%s", value, unit)
		rawConfig[info["name"]] = value
	}
	common.TraverseStruct(data, f)
	config["last_updated"] = time.Now().Format(time.RFC3339Nano)
	ls.pagesLock.Lock()
	ls.pages[name] = config
	ls.rawPages[name] = rawConfig
	ls.pagesLock.Unlock()
	slog.Debug("published to web", "url", name)
}

func (ls *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	ls.pagesLock.RLock()
	page, ok := ls.pages[path]
	ls.pagesLock.RUnlock()
	if !ok {
		// Serve static files
		staticHandler.ServeHTTP(w, r)
		return
	}
	query := r.URL.Query()
	page = filterFields(page, query.Get("fields"))

	if query.Get("format") == "json" {
		j, err := json.Marshal(page)
		if err != nil {
			slog.Error("error formatting json", "path", path, "error", err)
			http.Error(w, "500 server error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(j)
		return
	}
	keys := slices.Sorted(maps.Keys(page))
	w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
	for _, k := range keys {
		_, _ = w.Write(fmt.Appendf(nil, "%s: %v\n", k, page[k]))
	}
	slog.Debug("served from web", "url", path)
}

// ServeMetrics writes all numeric published fields in Prometheus text exposition format.
func (ls *Server) ServeMetrics(w http.ResponseWriter, _ *http.Request) {
	// Render under the lock but write after releasing it, so a slow client
	// can't block Publish (and the pollers behind it).
	var buf bytes.Buffer
	ls.pagesLock.RLock()
	for path, page := range ls.rawPages {
		// Use full path as source so dashboard can find it
		source := strings.ReplaceAll(path, "\"", "\\\"")
		for key, value := range page {
			val := reflect.ValueOf(value)
			var floatVal float64
			if val.CanFloat() {
				floatVal = val.Float()
			} else if val.CanInt() {
				floatVal = float64(val.Int())
			} else if val.CanUint() {
				floatVal = float64(val.Uint())
			} else {
				continue
			}

			metricName := "wombatt_" + strings.ToLower(metricNameSanitizer.ReplaceAllString(key, "_"))
			fmt.Fprintf(&buf, "%s{source=\"%s\"} %v\n", metricName, source, floatVal)
		}
	}
	ls.pagesLock.RUnlock()

	w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
	_, _ = w.Write(buf.Bytes())
}

func filterFields(page map[string]any, fields string) map[string]any {
	if fields == "" {
		return page
	}
	newPage := make(map[string]any)
	for k := range strings.SplitSeq(fields, ",") {
		if v, ok := page[k]; ok {
			newPage[k] = v
		}
	}
	return newPage
}
