package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	baseURL    string
	adminKey   string
	httpClient *http.Client
	sseClient  *http.Client
	verbose    bool
}

func NewClient(baseURL, adminKey string, timeout time.Duration, verbose bool) *Client {
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	}

	sseTransport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
	}

	return &Client{
		baseURL:  normalizeBaseURL(baseURL),
		adminKey: strings.TrimSpace(adminKey),
		httpClient: &http.Client{
			Timeout:   timeout,
			Transport: transport,
		},
		sseClient: &http.Client{
			Transport: sseTransport,
		},
		verbose: verbose,
	}
}

func normalizeBaseURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return ""
	}
	if strings.HasSuffix(trimmed, "/api/v1") {
		return trimmed
	}
	return trimmed + "/api/v1"
}

func (c *Client) ListAllAccounts(ctx context.Context, filters ListFilters, pageSize int) ([]Account, error) {
	if pageSize <= 0 {
		pageSize = 200
	}
	if pageSize > 1000 {
		pageSize = 1000
	}

	var all []Account
	for page := 1; ; page++ {
		resp, err := c.listAccountsPage(ctx, filters, page, pageSize)
		if err != nil {
			return nil, err
		}
		all = append(all, resp.Items...)
		if page >= resp.Pages || len(resp.Items) == 0 {
			break
		}
	}
	return all, nil
}

func (c *Client) listAccountsPage(ctx context.Context, filters ListFilters, page, pageSize int) (*PaginatedResponse[Account], error) {
	q := url.Values{}
	q.Set("page", fmt.Sprintf("%d", page))
	q.Set("page_size", fmt.Sprintf("%d", pageSize))
	if filters.Status != "" {
		q.Set("status", filters.Status)
	}
	if filters.Platform != "" {
		q.Set("platform", filters.Platform)
	}
	if filters.Type != "" {
		q.Set("type", filters.Type)
	}
	if filters.Group != "" {
		q.Set("group", filters.Group)
	}
	if filters.Search != "" {
		q.Set("search", filters.Search)
	}

	resp := new(PaginatedResponse[Account])
	if err := c.doJSON(ctx, http.MethodGet, "/admin/accounts", q, nil, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *Client) DeleteAccount(ctx context.Context, accountID int64) error {
	var payload map[string]any
	return c.doJSON(ctx, http.MethodDelete, fmt.Sprintf("/admin/accounts/%d", accountID), nil, nil, &payload)
}

func (c *Client) GetAvailableModels(ctx context.Context, accountID int64) ([]Model, error) {
	var models []Model
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/admin/accounts/%d/models", accountID), nil, nil, &models); err != nil {
		return nil, err
	}
	return models, nil
}

func (c *Client) GetAllGroups(ctx context.Context, platform string) ([]Group, error) {
	q := url.Values{}
	if strings.TrimSpace(platform) != "" {
		q.Set("platform", strings.TrimSpace(platform))
	}
	var groups []Group
	if err := c.doJSON(ctx, http.MethodGet, "/admin/groups/all", q, nil, &groups); err != nil {
		return nil, err
	}
	return groups, nil
}

func (c *Client) UpdateAccountStatus(ctx context.Context, accountID int64, status, errorMessage string) error {
	payload := map[string]any{
		"status": strings.TrimSpace(status),
	}
	if trimmed := strings.TrimSpace(errorMessage); trimmed != "" {
		payload["error_message"] = trimmed
	}
	var updated Account
	return c.doJSON(ctx, http.MethodPut, fmt.Sprintf("/admin/accounts/%d", accountID), nil, payload, &updated)
}

func (c *Client) doJSON(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	return c.doJSONWithRetry(ctx, method, path, query, body, out, 3)
}

func (c *Client) doJSONWithRetry(ctx context.Context, method, path string, query url.Values, body any, out any, attempts int) error {
	if attempts < 1 {
		attempts = 1
	}

	var bodyBytes []byte
	var err error
	if body != nil {
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request body: %w", err)
		}
	}

	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		lastErr = c.doJSONOnce(ctx, method, path, query, bodyBytes, out)
		if lastErr == nil {
			return nil
		}
		if attempt == attempts || !isRetryableError(lastErr) {
			return lastErr
		}
		if err := sleepContext(ctx, backoffDuration(attempt)); err != nil {
			return err
		}
	}
	return lastErr
}

func (c *Client) doJSONOnce(ctx context.Context, method, path string, query url.Values, bodyBytes []byte, out any) error {
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	var bodyReader io.Reader
	if bodyBytes != nil {
		bodyReader = bytes.NewReader(bodyBytes)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("x-api-key", c.adminKey)
	if bodyBytes != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read response body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return decodeAPIError(resp.StatusCode, respBody)
	}

	if out == nil {
		return nil
	}

	if len(respBody) == 0 {
		return nil
	}

	return decodeEnvelope(respBody, out)
}

func decodeEnvelope(respBody []byte, out any) error {
	var raw APIEnvelope[json.RawMessage]
	if err := json.Unmarshal(respBody, &raw); err != nil {
		return fmt.Errorf("decode response envelope: %w", err)
	}
	if raw.Code != 0 {
		return fmt.Errorf("api error: code=%d message=%s reason=%s", raw.Code, raw.Message, raw.Reason)
	}
	if len(raw.Data) == 0 || string(raw.Data) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw.Data, out); err != nil {
		return fmt.Errorf("decode response data: %w", err)
	}
	return nil
}

func decodeAPIError(statusCode int, respBody []byte) error {
	var raw APIEnvelope[json.RawMessage]
	if err := json.Unmarshal(respBody, &raw); err == nil && raw.Message != "" {
		return &httpStatusError{StatusCode: statusCode, Message: raw.Message, Reason: raw.Reason}
	}
	msg := strings.TrimSpace(string(respBody))
	if msg == "" {
		msg = http.StatusText(statusCode)
	}
	return &httpStatusError{StatusCode: statusCode, Message: msg}
}

type httpStatusError struct {
	StatusCode int
	Message    string
	Reason     string
}

func (e *httpStatusError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("http %d: %s (%s)", e.StatusCode, e.Message, e.Reason)
	}
	return fmt.Sprintf("http %d: %s", e.StatusCode, e.Message)
}

func isRetryableError(err error) bool {
	if err == nil {
		return false
	}
	var statusErr *httpStatusError
	if errors.As(err, &statusErr) {
		return statusErr.StatusCode == http.StatusRequestTimeout || statusErr.StatusCode == http.StatusTooManyRequests || statusErr.StatusCode >= 500
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func backoffDuration(attempt int) time.Duration {
	switch attempt {
	case 1:
		return time.Second
	case 2:
		return 2 * time.Second
	default:
		return 4 * time.Second
	}
}
