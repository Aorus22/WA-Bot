package bootstrap

import (
	"context"
	"fmt"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gorilla/mux"

	"wa-bot/internal/config"
	"wa-bot/internal/platform/httpx"
	"wa-bot/internal/platform/ws"
)

type Server struct {
	httpServer *http.Server
	router     *mux.Router
	hub        *ws.Hub
	cfg        *config.EnvConfig
}

func NewServer(cfg *config.EnvConfig, router *mux.Router, hub *ws.Hub) *Server {
	setupStaticRoutes(router)
	return &Server{
		router: router,
		hub:    hub,
		cfg:    cfg,
	}
}

func (s *Server) BindPort() (net.Listener, int, error) {
	port := s.cfg.Get("PORT")
	if port == "" {
		port = ":3000"
	}
	ln, err := net.Listen("tcp", "0.0.0.0"+port)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to listen: %w", err)
	}
	return ln, ln.Addr().(*net.TCPAddr).Port, nil
}

func (s *Server) StartWithListener(ln net.Listener) error {
	go s.hub.Run()
	handler := http.Handler(s.router)
	handler = httpx.CORS(handler)
	handler = httpx.Recovery(handler)
	handler = httpx.Logging(handler)

	s.httpServer = &http.Server{
		Handler:      handler,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  120 * time.Second,
	}
	fmt.Printf("Server running on port %d\n", ln.Addr().(*net.TCPAddr).Port)
	return s.httpServer.Serve(ln)
}

func (s *Server) Stop() {
	if s.httpServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = s.httpServer.Shutdown(ctx)
	}
}

func setupStaticRoutes(r *mux.Router) {
	_ = mime.AddExtensionType(".js", "application/javascript")
	_ = mime.AddExtensionType(".mjs", "application/javascript")
	_ = mime.AddExtensionType(".css", "text/css")
	_ = mime.AddExtensionType(".wasm", "application/wasm")

	candidates := []string{
		os.Getenv("WEB_DIST_PATH"),
		os.Getenv("FRONTEND_DIST_PATH"),
		filepath.Join(".", "web", "dist"),
		filepath.Join(".", "frontend", "dist"),
		filepath.Join("..", "web", "dist"),
		filepath.Join("..", "frontend", "dist"),
	}

	resolveDistPath := func() string {
		for _, p := range candidates {
			if p == "" {
				continue
			}
			if info, err := os.Stat(p); err == nil && info.IsDir() {
				if _, err := os.Stat(filepath.Join(p, "index.html")); err == nil {
					return p
				}
			}
		}
		return ""
	}

	r.PathPrefix("/").Handler(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		distPath := resolveDistPath()
		if distPath == "" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("Frontend build not found. Please run 'npm run build' inside web directory."))
			return
		}
		reqPath := filepath.Clean(req.URL.Path)
		if reqPath == "/" || reqPath == "." {
			http.ServeFile(w, req, filepath.Join(distPath, "index.html"))
			return
		}
		filePath := filepath.Join(distPath, reqPath)
		if info, err := os.Stat(filePath); err == nil && !info.IsDir() {
			http.ServeFile(w, req, filePath)
			return
		}
		http.ServeFile(w, req, filepath.Join(distPath, "index.html"))
	}))
}
