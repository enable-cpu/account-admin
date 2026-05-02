package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

func (c *Client) TestAccount(ctx context.Context, accountID int64, modelID string, totalTimeout, idleTimeout time.Duration) (StreamResult, error) {
	var lastResult StreamResult
	for attempt := 1; attempt <= 2; attempt++ {
		result, err := c.testAccountOnce(ctx, accountID, modelID, totalTimeout, idleTimeout)
		lastResult = result
		if err == nil {
			return result, nil
		}
		if attempt == 2 || result.HadEvent || !isRetryableError(err) {
			return result, err
		}
	}
	return lastResult, fmt.Errorf("test account failed")
}

func (c *Client) testAccountOnce(ctx context.Context, accountID int64, modelID string, totalTimeout, idleTimeout time.Duration) (StreamResult, error) {
	ctx, cancel := context.WithTimeout(ctx, totalTimeout)
	defer cancel()

	payload := map[string]string{
		"model_id": modelID,
		"prompt":   "",
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return StreamResult{}, fmt.Errorf("marshal test request: %w", err)
	}

	endpoint := fmt.Sprintf("%s/admin/accounts/%d/test", c.baseURL, accountID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return StreamResult{}, err
	}
	req.Header.Set("x-api-key", c.adminKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	resp, err := c.sseClient.Do(req)
	if err != nil {
		return StreamResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return StreamResult{}, fmt.Errorf("http %d and failed to read body: %w", resp.StatusCode, readErr)
		}
		return StreamResult{}, decodeAPIError(resp.StatusCode, respBody)
	}

	var idleTimedOut atomic.Bool
	activity := make(chan struct{}, 1)
	done := make(chan struct{})
	go watchStreamIdle(resp.Body, idleTimeout, activity, done, &idleTimedOut)
	defer close(done)

	reader := bufio.NewReader(resp.Body)
	var result StreamResult
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if err == io.EOF {
				break
			}
			if idleTimedOut.Load() {
				return result, fmt.Errorf("stream idle timeout after %s", idleTimeout)
			}
			return result, fmt.Errorf("read sse stream: %w", err)
		}
		nonBlockingNotify(activity)
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "data:") {
			continue
		}

		payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
		if payload == "" {
			continue
		}

		var event TestEvent
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			return result, fmt.Errorf("decode sse event: %w", err)
		}
		result.HadEvent = true
		if event.Model != "" {
			result.ModelID = event.Model
		}

		switch event.Type {
		case "content":
			result.ResponseText += event.Text
		case "image":
			result.ImageCount++
		case "error":
			if event.Error == "" {
				event.Error = "unknown test error"
			}
			return result, fmt.Errorf(event.Error)
		case "test_complete":
			if event.Success {
				if result.ModelID == "" {
					result.ModelID = modelID
				}
				return result, nil
			}
			if event.Error == "" {
				event.Error = "test completed without success"
			}
			return result, fmt.Errorf(event.Error)
		}
	}

	if idleTimedOut.Load() {
		return result, fmt.Errorf("stream idle timeout after %s", idleTimeout)
	}
	if !result.HadEvent {
		return result, fmt.Errorf("stream ended before any events were received")
	}
	return result, fmt.Errorf("stream ended before test_complete")
}

func watchStreamIdle(body io.Closer, idleTimeout time.Duration, activity <-chan struct{}, done <-chan struct{}, idleTimedOut *atomic.Bool) {
	if idleTimeout <= 0 {
		<-done
		return
	}
	timer := time.NewTimer(idleTimeout)
	defer timer.Stop()
	for {
		select {
		case <-done:
			return
		case <-activity:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(idleTimeout)
		case <-timer.C:
			idleTimedOut.Store(true)
			_ = body.Close()
			return
		}
	}
}

func nonBlockingNotify(ch chan<- struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
