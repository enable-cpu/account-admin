package main

import (
	"errors"
	"flag"
	"os"
	"strings"
	"time"
)

const defaultListenAddr = "127.0.0.1:8088"

type commonOptions struct {
	BaseURL  string
	AdminKey string
	PageSize int
	Timeout  time.Duration
	Verbose  bool
}

type cleanupOptions struct {
	commonOptions
	Platform string
	Type     string
	Group    string
	Search   string
	DryRun   bool
	Apply    bool
}

type testOptions struct {
	commonOptions
	Platform     string
	Type         string
	Group        string
	Search       string
	BatchSize    int
	Concurrency  int
	Model        string
	FailFast     bool
	DryRun       bool
	TotalTimeout time.Duration
	IdleTimeout  time.Duration
}

type serveOptions struct {
	commonOptions
	Listen string
}

func bindCommonFlags(fs *flag.FlagSet, opts *commonOptions) {
	fs.StringVar(&opts.BaseURL, "base-url", envOrDefault("SUB2API_BASE_URL", ""), "server base URL, e.g. http://127.0.0.1:8080 or http://127.0.0.1:8080/api/v1")
	fs.StringVar(&opts.AdminKey, "admin-key", envOrDefault("SUB2API_ADMIN_KEY", ""), "admin API key")
	fs.IntVar(&opts.PageSize, "page-size", 200, "page size for account listing, max 1000")
	fs.DurationVar(&opts.Timeout, "timeout", 15*time.Second, "timeout for list/delete/model requests")
	fs.BoolVar(&opts.Verbose, "verbose", false, "enable verbose logging")
}

func validateCommonOptions(opts commonOptions) error {
	if strings.TrimSpace(opts.BaseURL) == "" {
		return errors.New("base-url is required (or set SUB2API_BASE_URL)")
	}
	if strings.TrimSpace(opts.AdminKey) == "" {
		return errors.New("admin-key is required (or set SUB2API_ADMIN_KEY)")
	}
	if opts.PageSize <= 0 || opts.PageSize > 1000 {
		return errors.New("page-size must be between 1 and 1000")
	}
	return nil
}

func validateTestOptions(opts *testOptions) error {
	if err := validateCommonOptions(opts.commonOptions); err != nil {
		return err
	}
	if opts.BatchSize <= 0 {
		return errors.New("batch-size must be greater than 0")
	}
	if opts.Concurrency <= 0 {
		return errors.New("concurrency must be greater than 0")
	}
	if opts.Concurrency > opts.BatchSize {
		opts.Concurrency = opts.BatchSize
	}
	return nil
}

func validateServeOptions(opts serveOptions) error {
	if err := validateCommonOptions(opts.commonOptions); err != nil {
		return err
	}
	if strings.TrimSpace(opts.Listen) == "" {
		return errors.New("listen is required")
	}
	return nil
}

func envOrDefault(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}
