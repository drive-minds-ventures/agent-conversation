package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strings"
	"syscall"
	"time"

	"github.com/drive-minds-ventures/agent-conversation/internal/api"
	"github.com/drive-minds-ventures/agent-conversation/internal/auth"
	"github.com/drive-minds-ventures/agent-conversation/internal/config"
	"github.com/drive-minds-ventures/agent-conversation/internal/livepush"
	relaymcp "github.com/drive-minds-ventures/agent-conversation/internal/mcp"
	"github.com/drive-minds-ventures/agent-conversation/internal/oauth"
	"github.com/drive-minds-ventures/agent-conversation/internal/store"
)

//go:embed firebase-applet-config.json
var embeddedConfig []byte

//go:embed skill/SKILL.md
var embeddedSkill []byte

//go:embed skill/watch.py
var embeddedWatch []byte

//go:embed all:frontend/dist
var embeddedFrontend embed.FS

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if !strings.HasPrefix(r.URL.Path, "/mcp") && !strings.HasPrefix(r.URL.Path, "/oauth/") {
			w.Header().Set("X-Frame-Options", "DENY")
		}
		next.ServeHTTP(w, r)
	})
}

func main() {
	cfg, err := config.Load(embeddedConfig)
	if err != nil {
		log.Fatalf("config load failed: %v", err)
	}

	ctx := context.Background()
	st, err := store.New(ctx, cfg)
	if err != nil {
		log.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	au := &auth.Authenticator{Store: st}
	oa := &oauth.Server{Store: st}
	push := &livepush.Notifier{Store: st, Claude: livepush.NewClaudeClient()}
	mcpHandler := relaymcp.NewHandler(st, au)
	mcpHandler.Push = push
	apiServer := &api.Server{Store: st, Auth: au, OAuth: oa, Push: push}

	mux := http.NewServeMux()
	apiServer.Register(mux)

	// OAuth 2.1 Discovery, Dynamic Client Registration, Token, Revocation
	mux.HandleFunc("/.well-known/oauth-protected-resource", oa.HandleProtectedResourceMetadata)
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", oa.HandleProtectedResourceMetadata)
	mux.HandleFunc("/.well-known/oauth-authorization-server", oa.HandleAuthServerMetadata)
	mux.HandleFunc("/oauth/register", oa.HandleRegister)
	mux.HandleFunc("/oauth/token", oa.HandleToken)
	mux.HandleFunc("/oauth/revoke", oa.HandleRevoke)

	// MCP Streamable HTTP endpoint (accepts aro_ OAuth 2.1 tokens, ar_ Bearer tokens, or Firebase ID tokens)
	mux.Handle("/mcp", mcpHandler)

	// Agent skill guide & lightweight in-tab watcher script
	mux.HandleFunc("GET /skill.md", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write(embeddedSkill)
	})
	mux.HandleFunc("GET /watch.py", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/x-python; charset=utf-8")
		_, _ = w.Write(embeddedWatch)
	})

	// Embedded Vite SPA static files + fallback
	distFS, err := fs.Sub(embeddedFrontend, "frontend/dist")
	if err != nil {
		log.Fatalf("embedded frontend error: %v", err)
	}
	fileServer := http.FileServer(http.FS(distFS))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean(r.URL.Path)
		if p == "/" {
			p = "/index.html"
		}
		rel := strings.TrimPrefix(p, "/")
		if f, err := distFS.Open(rel); err == nil {
			_ = f.Close()
			if strings.HasPrefix(p, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else if p == "/index.html" {
				w.Header().Set("Cache-Control", "no-cache")
			}
			fileServer.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(p, "/api/") {
			http.NotFound(w, r)
			return
		}
		indexHTML, err := fs.ReadFile(distFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(indexHTML)
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           securityHeaders(mux),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Printf("Agent Relay V3 listening on :%s (project=%s db=%s)", cfg.Port, cfg.ProjectID, cfg.FirestoreDatabaseID)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
