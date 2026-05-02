package main

import (
	"context"
	"encoding/json"
	"html/template"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type HTTPHandler struct {
	opts       serveOptions
	client     *Client
	jobManager *JobManager
	tmpl       *template.Template
	mux        *http.ServeMux
}

type indexData struct {
	Listen  string
	BaseURL string
	Version string
}

type configResponse struct {
	Listen      string `json:"listen"`
	BaseURL     string `json:"base_url"`
	HasAdminKey bool   `json:"has_admin_key"`
	PageSize    int    `json:"page_size"`
	TimeoutMS   int64  `json:"timeout_ms"`
}

type accountsResponse struct {
	Items []Account `json:"items"`
	Total int       `json:"total"`
}

type cleanupJobRequest struct {
	Platform string `json:"platform"`
	Type     string `json:"type"`
	Group    string `json:"group"`
	Search   string `json:"search"`
	DryRun   bool   `json:"dry_run"`
}

type testJobRequest struct {
	Platform     string `json:"platform"`
	Type         string `json:"type"`
	Group        string `json:"group"`
	Search       string `json:"search"`
	BatchSize    int    `json:"batch_size"`
	Concurrency  int    `json:"concurrency"`
	Model        string `json:"model"`
	FailFast     bool   `json:"fail_fast"`
	DryRun       bool   `json:"dry_run"`
	TotalTimeout string `json:"total_timeout"`
	IdleTimeout  string `json:"idle_timeout"`
}

func NewHTTPHandler(opts serveOptions, client *Client, jobManager *JobManager, tmpl *template.Template) http.Handler {
	h := &HTTPHandler{
		opts:       opts,
		client:     client,
		jobManager: jobManager,
		tmpl:       tmpl,
		mux:        http.NewServeMux(),
	}
	h.routes()
	return h
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	h.mux.ServeHTTP(w, r)
}

func (h *HTTPHandler) routes() {
	h.mux.HandleFunc("GET /", h.handleIndex)
	h.mux.HandleFunc("GET /static/app.js", h.handleStatic("web/static/app.js", "application/javascript; charset=utf-8"))
	h.mux.HandleFunc("GET /static/styles.css", h.handleStatic("web/static/styles.css", "text/css; charset=utf-8"))
	h.mux.HandleFunc("GET /api/config", h.handleConfig)
	h.mux.HandleFunc("GET /api/filter-options", h.handleFilterOptions)
	h.mux.HandleFunc("GET /api/accounts", h.handleAccounts)
	h.mux.HandleFunc("GET /api/jobs", h.handleJobs)
	h.mux.HandleFunc("POST /api/jobs/cleanup-errors", h.handleCreateCleanupJob)
	h.mux.HandleFunc("POST /api/jobs/test-active", h.handleCreateTestJob)
	h.mux.HandleFunc("GET /api/jobs/", h.handleJobRoutes)
	h.mux.HandleFunc("POST /api/jobs/", h.handleJobRoutes)
}

func (h *HTTPHandler) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data := indexData{Listen: h.opts.Listen, BaseURL: h.opts.BaseURL, Version: "local"}
	if err := h.tmpl.ExecuteTemplate(w, "index.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *HTTPHandler) handleStatic(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		content, err := webFS.ReadFile(name)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(content)
	}
}

func (h *HTTPHandler) handleConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, configResponse{
		Listen:      h.opts.Listen,
		BaseURL:     h.opts.BaseURL,
		HasAdminKey: strings.TrimSpace(h.opts.AdminKey) != "",
		PageSize:    h.opts.PageSize,
		TimeoutMS:   h.opts.Timeout.Milliseconds(),
	})
}

func (h *HTTPHandler) handleFilterOptions(w http.ResponseWriter, r *http.Request) {
	accounts, err := h.client.ListAllAccounts(r.Context(), ListFilters{}, h.opts.PageSize)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	groups, err := h.client.GetAllGroups(r.Context(), "")
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, buildFilterOptions(accounts, groups))
}

func (h *HTTPHandler) handleAccounts(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status == "" {
		writeError(w, http.StatusBadRequest, "status is required")
		return
	}
	filters := ListFilters{
		Status:   status,
		Platform: strings.TrimSpace(r.URL.Query().Get("platform")),
		Type:     strings.TrimSpace(r.URL.Query().Get("type")),
		Group:    strings.TrimSpace(r.URL.Query().Get("group")),
		Search:   strings.TrimSpace(r.URL.Query().Get("search")),
	}
	accounts, err := h.client.ListAllAccounts(r.Context(), filters, h.opts.PageSize)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	sortAccounts(accounts)
	writeJSON(w, http.StatusOK, accountsResponse{Items: accounts, Total: len(accounts)})
}

func (h *HTTPHandler) handleJobs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.jobManager.List())
}

func (h *HTTPHandler) handleCreateCleanupJob(w http.ResponseWriter, r *http.Request) {
	if !h.checkLocalMutation(w, r) {
		return
	}
	var req cleanupJobRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	job := h.jobManager.Create("cleanup-errors")
	job.Start(context.Background(), func(ctx context.Context, job *Job) {
		runCleanupJob(ctx, job, h.client, cleanupOptions{
			commonOptions: h.opts.commonOptions,
			Platform:      req.Platform,
			Type:          req.Type,
			Group:         req.Group,
			Search:        req.Search,
			DryRun:        req.DryRun,
		})
	})
	writeJSON(w, http.StatusAccepted, job.Snapshot())
}

func (h *HTTPHandler) handleCreateTestJob(w http.ResponseWriter, r *http.Request) {
	if !h.checkLocalMutation(w, r) {
		return
	}
	var req testJobRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	totalTimeout, err := parseDurationOrDefault(req.TotalTimeout, 120*time.Second)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid total_timeout")
		return
	}
	idleTimeout, err := parseDurationOrDefault(req.IdleTimeout, 30*time.Second)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid idle_timeout")
		return
	}
	opts := testOptions{
		commonOptions: h.opts.commonOptions,
		Platform:      req.Platform,
		Type:          req.Type,
		Group:         req.Group,
		Search:        req.Search,
		BatchSize:     req.BatchSize,
		Concurrency:   req.Concurrency,
		Model:         req.Model,
		FailFast:      req.FailFast,
		DryRun:        req.DryRun,
		TotalTimeout:  totalTimeout,
		IdleTimeout:   idleTimeout,
	}
	if opts.BatchSize == 0 {
		opts.BatchSize = 20
	}
	if opts.Concurrency == 0 {
		opts.Concurrency = 5
	}
	if err := validateTestOptions(&opts); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	job := h.jobManager.Create("test-active")
	job.Start(context.Background(), func(ctx context.Context, job *Job) {
		runTestJob(ctx, job, h.client, opts)
	})
	writeJSON(w, http.StatusAccepted, job.Snapshot())
}

func (h *HTTPHandler) handleJobRoutes(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/jobs/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	job, ok := h.jobManager.Get(parts[0])
	if !ok {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}

	if len(parts) == 1 && r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, job.Snapshot())
		return
	}
	if len(parts) == 2 && parts[1] == "cancel" && r.Method == http.MethodPost {
		if !h.checkLocalMutation(w, r) {
			return
		}
		if !job.Cancel() {
			writeError(w, http.StatusConflict, "job is not cancelable")
			return
		}
		writeJSON(w, http.StatusOK, job.Snapshot())
		return
	}
	if len(parts) == 2 && parts[1] == "events" && r.Method == http.MethodGet {
		h.handleJobEvents(w, r, job)
		return
	}
	http.NotFound(w, r)
}

func (h *HTTPHandler) handleJobEvents(w http.ResponseWriter, r *http.Request, job *Job) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	afterSeq, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	for _, event := range job.EventsSince(afterSeq) {
		payload, err := encodeSSEEvent(event)
		if err != nil {
			return
		}
		_, _ = w.Write(payload)
		flusher.Flush()
	}

	events, unsubscribe := job.Subscribe()
	defer unsubscribe()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-events:
			if !ok {
				return
			}
			payload, err := encodeSSEEvent(event)
			if err != nil {
				return
			}
			_, _ = w.Write(payload)
			flusher.Flush()
			if event.Snapshot.Status == "succeeded" || event.Snapshot.Status == "failed" || event.Snapshot.Status == "canceled" {
				return
			}
		}
	}
}

func (h *HTTPHandler) checkLocalMutation(w http.ResponseWriter, r *http.Request) bool {
	return true
}

func allowedHostsForListen(listen string) map[string]struct{} {
	allowed := map[string]struct{}{strings.TrimSpace(listen): {}}
	host, port, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil {
		return allowed
	}
	if host == "127.0.0.1" || host == "0.0.0.0" || host == "localhost" {
		allowed["localhost:"+port] = struct{}{}
		allowed["127.0.0.1:"+port] = struct{}{}
	}
	return allowed
}

func buildFilterOptions(accounts []Account, groups []Group) FilterOptions {
	platformSet := map[string]struct{}{}
	typeSet := map[string]struct{}{}
	groupOptions := make([]SelectOption, 0, len(groups))
	for _, account := range accounts {
		platform := strings.TrimSpace(account.Platform)
		if platform != "" {
			platformSet[platform] = struct{}{}
		}
		accountType := strings.TrimSpace(account.Type)
		if accountType != "" {
			typeSet[accountType] = struct{}{}
		}
	}
	for _, group := range groups {
		name := strings.TrimSpace(group.Name)
		if name == "" {
			continue
		}
		label := name
		platform := strings.TrimSpace(group.Platform)
		if platform != "" {
			label = name + " (" + platform + ")"
		}
		groupOptions = append(groupOptions, SelectOption{Value: name, Label: label})
	}
	return FilterOptions{
		Platforms: buildSortedOptions(platformSet),
		Types:     buildSortedOptions(typeSet),
		Groups:    sortSelectOptions(groupOptions),
	}
}

func buildSortedOptions(values map[string]struct{}) []SelectOption {
	options := make([]SelectOption, 0, len(values))
	for value := range values {
		options = append(options, SelectOption{Value: value, Label: value})
	}
	return sortSelectOptions(options)
}

func sortSelectOptions(options []SelectOption) []SelectOption {
	sort.Slice(options, func(i, j int) bool {
		return strings.ToLower(options[i].Label) < strings.ToLower(options[j].Label)
	})
	return options
}

func parseDurationOrDefault(raw string, fallback time.Duration) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	return time.ParseDuration(raw)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
