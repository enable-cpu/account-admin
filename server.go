package main

import (
	"embed"
	"html/template"
	"net/http"
)

//go:embed web/templates/index.html web/static/app.js web/static/styles.css
var webFS embed.FS

type WebServer struct {
	httpServer *http.Server
}

func NewWebServer(opts serveOptions) (*WebServer, error) {
	client := NewClient(opts.BaseURL, opts.AdminKey, opts.Timeout, opts.Verbose)
	jobManager := NewJobManager()
	tmpl, err := template.ParseFS(webFS, "web/templates/index.html")
	if err != nil {
		return nil, err
	}
	handler := NewHTTPHandler(opts, client, jobManager, tmpl)
	return &WebServer{
		httpServer: &http.Server{
			Addr:    opts.Listen,
			Handler: handler,
		},
	}, nil
}

func (s *WebServer) ListenAndServe() error {
	return s.httpServer.ListenAndServe()
}
