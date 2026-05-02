package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"
)

const (
	exitOK      = 0
	exitFailure = 1
	exitNoOp    = 2
	exitPartial = 3
)

func main() {
	os.Exit(run())
}

func run() int {
	if err := loadDotEnv(".env"); err != nil {
		fmt.Fprintf(os.Stderr, "load .env: %v\n", err)
		return exitFailure
	}
	if len(os.Args) < 2 {
		printUsage()
		return exitFailure
	}

	switch os.Args[1] {
	case "cleanup-errors":
		return runCleanupErrors(os.Args[2:])
	case "test-active":
		return runTestActive(os.Args[2:])
	case "serve":
		return runServe(os.Args[2:])
	case "help", "-h", "--help":
		printUsage()
		return exitOK
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand: %s\n\n", os.Args[1])
		printUsage()
		return exitFailure
	}
}

func runCleanupErrors(args []string) int {
	fs := flag.NewFlagSet("cleanup-errors", flag.ContinueOnError)
	opts := cleanupOptions{}
	bindCommonFlags(fs, &opts.commonOptions)
	fs.StringVar(&opts.Platform, "platform", "", "filter by platform")
	fs.StringVar(&opts.Type, "type", "", "filter by account type")
	fs.StringVar(&opts.Group, "group", "", "filter by group")
	fs.StringVar(&opts.Search, "search", "", "filter by search text")
	fs.BoolVar(&opts.DryRun, "dry-run", true, "show accounts without deleting them")
	fs.BoolVar(&opts.Apply, "apply", false, "actually delete matched accounts")
	if err := fs.Parse(args); err != nil {
		return exitFailure
	}
	if opts.Apply {
		opts.DryRun = false
	}
	if err := validateCommonOptions(opts.commonOptions); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitFailure
	}

	client := NewClient(opts.BaseURL, opts.AdminKey, opts.Timeout, opts.Verbose)
	ctx := context.Background()
	result, err := RunCleanupErrors(ctx, client, opts, OperationHooks{
		OnCleanupListed: func(accounts []Account) {
			fmt.Printf("Matched %d error accounts.\n", len(accounts))
			printCleanupCandidates(accounts)
		},
		OnDeleteResult: nil,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return exitFailure
	}
	if result.Matched == 0 {
		return exitNoOp
	}
	if result.DryRun {
		fmt.Println("Dry run only. Use --apply to delete these accounts.")
		return exitNoOp
	}

	printDeleteResults(result.Results)
	fmt.Printf("Summary: matched=%d deleted=%d failed=%d\n", result.Matched, result.Deleted, result.Failed)
	if result.Failed > 0 {
		return exitFailure
	}
	return exitOK
}

func runTestActive(args []string) int {
	fs := flag.NewFlagSet("test-active", flag.ContinueOnError)
	opts := testOptions{}
	bindCommonFlags(fs, &opts.commonOptions)
	fs.StringVar(&opts.Platform, "platform", "", "filter by platform")
	fs.StringVar(&opts.Type, "type", "", "filter by account type")
	fs.StringVar(&opts.Group, "group", "", "filter by group")
	fs.StringVar(&opts.Search, "search", "", "filter by search text")
	fs.IntVar(&opts.BatchSize, "batch-size", 20, "accounts per batch")
	fs.IntVar(&opts.Concurrency, "concurrency", 5, "parallel tests per batch")
	fs.StringVar(&opts.Model, "model", "", "explicit model id for all accounts")
	fs.BoolVar(&opts.FailFast, "fail-fast", false, "stop after a batch with failures")
	fs.BoolVar(&opts.DryRun, "dry-run", false, "list matched accounts without testing")
	fs.DurationVar(&opts.TotalTimeout, "total-timeout", 120*time.Second, "per-account total test timeout")
	fs.DurationVar(&opts.IdleTimeout, "idle-timeout", 30*time.Second, "per-account SSE idle timeout")
	if err := fs.Parse(args); err != nil {
		return exitFailure
	}
	if err := validateTestOptions(&opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitFailure
	}

	client := NewClient(opts.BaseURL, opts.AdminKey, opts.Timeout, opts.Verbose)
	ctx := context.Background()
	result, err := RunTestActive(ctx, client, opts, OperationHooks{
		OnTestListed: func(accounts []Account) {
			fmt.Printf("Matched %d active accounts.\n", len(accounts))
			printCleanupCandidates(accounts)
		},
		OnBatchStart: func(batchIndex, totalBatches, batchSize int) {
			fmt.Printf("Running batch %d/%d with %d accounts.\n", batchIndex, totalBatches, batchSize)
		},
		OnBatchComplete: func(batchIndex, totalBatches int, results []AccountTestResult) {
			printTestResults(results)
		},
		OnTestResult: nil,
		OnMessage: func(message string) {
			fmt.Println(message)
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return exitFailure
	}
	if result.Matched == 0 {
		return exitNoOp
	}
	if result.DryRun {
		fmt.Println("Dry run only. Re-run without --dry-run to execute tests.")
		return exitNoOp
	}

	fmt.Printf("Summary: matched=%d tested=%d passed=%d failed=%d skipped=%d\n", result.Matched, result.Tested, result.Passed, result.Failed, result.Skipped)
	if result.Failed > 0 {
		return exitPartial
	}
	return exitOK
}

func runServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	opts := serveOptions{}
	bindCommonFlags(fs, &opts.commonOptions)
	fs.StringVar(&opts.Listen, "listen", defaultListenAddr, "listen address for local web console")
	if err := fs.Parse(args); err != nil {
		return exitFailure
	}
	if err := validateServeOptions(opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitFailure
	}

	server, err := NewWebServer(opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "create web server: %v\n", err)
		return exitFailure
	}
	fmt.Printf("Web console listening on http://%s\n", opts.Listen)
	if err := server.ListenAndServe(); err != nil {
		fmt.Fprintf(os.Stderr, "serve: %v\n", err)
		return exitFailure
	}
	return exitOK
}

func printCleanupCandidates(accounts []Account) {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tPLATFORM\tTYPE\tSTATUS\tERROR")
	for _, account := range accounts {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\n", account.ID, account.Name, account.Platform, account.Type, account.Status, safeField(account.ErrorMessage))
	}
	w.Flush()
}

func printDeleteResults(results []DeleteResult) {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tRESULT\tERROR")
	for _, result := range results {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\n", result.AccountID, result.Name, result.Result, safeField(result.Error))
	}
	w.Flush()
}

func printTestResults(results []AccountTestResult) {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tPLATFORM\tTYPE\tMODEL\tRESULT\tLATENCY_MS\tERROR")
	for _, result := range results {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%d\t%s\n",
			result.AccountID,
			result.Name,
			result.Platform,
			result.Type,
			result.ModelID,
			result.Result,
			result.Latency.Milliseconds(),
			safeField(result.Error),
		)
	}
	w.Flush()
}

func safeField(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "-"
	}
	value = strings.ReplaceAll(value, "\t", " ")
	value = strings.ReplaceAll(value, "\n", " ")
	return value
}

func printUsage() {
	fmt.Println(`account-admin is a standalone Go CLI for Sub2API admin account operations.

Usage:
  account-admin <subcommand> [flags]

Subcommands:
  cleanup-errors   List status=error accounts and optionally delete them
  test-active      List status=active accounts and test them in batches
  serve            Start a local web console

Common environment variables:
  SUB2API_BASE_URL   Server URL, with or without /api/v1
  SUB2API_ADMIN_KEY  Admin API key

Configuration loading order:
  1. Existing process environment variables
  2. .env file in current directory
  3. Explicit command flags

Examples:
  account-admin cleanup-errors --base-url http://127.0.0.1:8080 --admin-key admin-xxx
  account-admin cleanup-errors --base-url http://127.0.0.1:8080 --admin-key admin-xxx --apply
  account-admin test-active --base-url http://127.0.0.1:8080 --admin-key admin-xxx --batch-size 10 --concurrency 3
  account-admin test-active --base-url http://127.0.0.1:8080 --admin-key admin-xxx --model claude-3-7-sonnet
  account-admin serve --base-url http://127.0.0.1:8080 --admin-key admin-xxx --listen 127.0.0.1:8088
`)
}
