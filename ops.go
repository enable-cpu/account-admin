package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var errNoAvailableModels = errors.New("no available models")

const expiredTokenMessage = "Provided authentication token is expired"

func RunCleanupErrors(ctx context.Context, client *Client, opts cleanupOptions, hooks OperationHooks) (CleanupRunResult, error) {
	filters := ListFilters{
		Status:   "error",
		Platform: strings.TrimSpace(opts.Platform),
		Type:     strings.TrimSpace(opts.Type),
		Group:    strings.TrimSpace(opts.Group),
		Search:   strings.TrimSpace(opts.Search),
	}

	accounts, err := client.ListAllAccounts(ctx, filters, opts.PageSize)
	if err != nil {
		return CleanupRunResult{}, fmt.Errorf("list accounts: %w", err)
	}
	sortAccounts(accounts)

	result := CleanupRunResult{
		Accounts: accounts,
		Matched:  len(accounts),
		DryRun:   opts.DryRun,
	}
	if hooks.OnCleanupListed != nil {
		hooks.OnCleanupListed(accounts)
	}
	if len(accounts) == 0 || opts.DryRun {
		return result, nil
	}

	results := make([]DeleteResult, 0, len(accounts))
	for _, account := range accounts {
		if err := ctx.Err(); err != nil {
			result.Results = results
			result.Deleted = result.Matched - result.Failed - (len(accounts) - len(results))
			return result, err
		}

		deleteResult := DeleteResult{AccountID: account.ID, Name: account.Name}
		if err := client.DeleteAccount(ctx, account.ID); err != nil {
			result.Failed++
			deleteResult.Result = "failed"
			deleteResult.Error = err.Error()
		} else {
			result.Deleted++
			deleteResult.Result = "deleted"
		}
		results = append(results, deleteResult)
		if hooks.OnDeleteResult != nil {
			hooks.OnDeleteResult(deleteResult)
		}
	}

	result.Results = results
	return result, nil
}

func RunTestActive(ctx context.Context, client *Client, opts testOptions, hooks OperationHooks) (TestRunResult, error) {
	filters := ListFilters{
		Status:   "active",
		Platform: strings.TrimSpace(opts.Platform),
		Type:     strings.TrimSpace(opts.Type),
		Group:    strings.TrimSpace(opts.Group),
		Search:   strings.TrimSpace(opts.Search),
	}

	accounts, err := client.ListAllAccounts(ctx, filters, opts.PageSize)
	if err != nil {
		return TestRunResult{}, fmt.Errorf("list accounts: %w", err)
	}
	sortAccounts(accounts)

	result := TestRunResult{
		Accounts: accounts,
		Matched:  len(accounts),
		DryRun:   opts.DryRun,
	}
	if hooks.OnTestListed != nil {
		hooks.OnTestListed(accounts)
	}
	if len(accounts) == 0 || opts.DryRun {
		return result, nil
	}

	batches := chunkAccounts(accounts, opts.BatchSize)
	results := make([]AccountTestResult, 0, len(accounts))
	for i, batch := range batches {
		if err := ctx.Err(); err != nil {
			result.Results = results
			result.Tested = len(results)
			return result, err
		}
		if hooks.OnBatchStart != nil {
			hooks.OnBatchStart(i+1, len(batches), len(batch))
		}

		batchResults := runTestBatch(ctx, client, batch, opts)
		if hooks.OnBatchComplete != nil {
			hooks.OnBatchComplete(i+1, len(batches), batchResults)
		}
		for _, testResult := range batchResults {
			results = append(results, testResult)
			result.Tested++
			switch testResult.Result {
			case "passed":
				result.Passed++
			case "failed":
				result.Failed++
			case "skipped":
				result.Skipped++
			}
			if hooks.OnTestResult != nil {
				hooks.OnTestResult(testResult)
			}
		}
		if opts.FailFast && result.Failed > 0 {
			if hooks.OnMessage != nil {
				hooks.OnMessage("Fail-fast enabled. Stopping after first failed batch.")
			}
			break
		}
	}

	result.Results = results
	return result, nil
}

func RunSingleAccountTest(ctx context.Context, client *Client, account Account, opts SingleTestOptions) AccountTestResult {
	result := AccountTestResult{
		AccountID: account.ID,
		Name:      account.Name,
		Platform:  account.Platform,
		Type:      account.Type,
	}

	modelID, err := ResolveModelForAccount(ctx, client, account.ID, opts.Model)
	if err != nil {
		if errors.Is(err, errNoAvailableModels) {
			result.Result = "skipped"
			result.Error = err.Error()
			return result
		}
		result.Result = "failed"
		result.Error = fmt.Sprintf("load models: %v", err)
		return result
	}

	result.ModelID = modelID
	startedAt := time.Now()
	streamResult, err := client.TestAccount(ctx, account.ID, modelID, opts.TotalTimeout, opts.IdleTimeout)
	result.Latency = time.Since(startedAt)
	result.ResponseText = streamResult.ResponseText
	if streamResult.ModelID != "" {
		result.ModelID = streamResult.ModelID
	}
	if err != nil {
		result.Result = "failed"
		result.Error = err.Error()
		if shouldMarkAccountError(result.Error, result.ResponseText) {
			if updateErr := client.UpdateAccountStatus(ctx, account.ID, "error", result.Error); updateErr != nil {
				result.StatusUpdateError = updateErr.Error()
			} else {
				result.StatusUpdated = true
			}
		}
		return result
	}
	result.Result = "passed"
	return result
}

func shouldMarkAccountError(errorMessage, responseText string) bool {
	combined := strings.ToLower(strings.TrimSpace(errorMessage + "\n" + responseText))
	if combined == "" {
		return false
	}
	return strings.Contains(combined, strings.ToLower(expiredTokenMessage))
}

func ResolveModelForAccount(ctx context.Context, client *Client, accountID int64, explicitModel string) (string, error) {
	modelID := strings.TrimSpace(explicitModel)
	if modelID != "" {
		return modelID, nil
	}

	models, err := client.GetAvailableModels(ctx, accountID)
	if err != nil {
		return "", err
	}
	if len(models) == 0 || strings.TrimSpace(models[0].ID) == "" {
		return "", errNoAvailableModels
	}
	return strings.TrimSpace(models[0].ID), nil
}

func runTestBatch(ctx context.Context, client *Client, accounts []Account, opts testOptions) []AccountTestResult {
	jobs := make(chan Account)
	resultsCh := make(chan AccountTestResult, len(accounts))
	var wg sync.WaitGroup

	workerCount := opts.Concurrency
	if workerCount > len(accounts) {
		workerCount = len(accounts)
	}
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for account := range jobs {
				if ctx.Err() != nil {
					return
				}
				resultsCh <- RunSingleAccountTest(ctx, client, account, SingleTestOptions{
					Model:        opts.Model,
					TotalTimeout: opts.TotalTimeout,
					IdleTimeout:  opts.IdleTimeout,
				})
			}
		}()
	}

	for _, account := range accounts {
		if ctx.Err() != nil {
			break
		}
		jobs <- account
	}
	close(jobs)
	wg.Wait()
	close(resultsCh)

	results := make([]AccountTestResult, 0, len(accounts))
	for result := range resultsCh {
		results = append(results, result)
	}
	sort.Slice(results, func(i, j int) bool {
		return results[i].AccountID < results[j].AccountID
	})
	return results
}

func sortAccounts(accounts []Account) {
	sort.Slice(accounts, func(i, j int) bool {
		return accounts[i].ID < accounts[j].ID
	})
}

func chunkAccounts(accounts []Account, size int) [][]Account {
	if size <= 0 {
		size = 20
	}
	chunks := make([][]Account, 0, (len(accounts)+size-1)/size)
	for start := 0; start < len(accounts); start += size {
		end := start + size
		if end > len(accounts) {
			end = len(accounts)
		}
		chunks = append(chunks, accounts[start:end])
	}
	return chunks
}
