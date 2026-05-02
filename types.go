package main

import "time"

type APIEnvelope[T any] struct {
	Code     int               `json:"code"`
	Message  string            `json:"message"`
	Reason   string            `json:"reason,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
	Data     T                 `json:"data"`
}

type PaginatedResponse[T any] struct {
	Items    []T `json:"items"`
	Total    int `json:"total"`
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	Pages    int `json:"pages"`
}

type Account struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Platform     string `json:"platform"`
	Type         string `json:"type"`
	Status       string `json:"status"`
	ErrorMessage string `json:"error_message"`
}

type Model struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
}

type Group struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Status   string `json:"status"`
}

type SelectOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type FilterOptions struct {
	Platforms []SelectOption `json:"platforms"`
	Types     []SelectOption `json:"types"`
	Groups    []SelectOption `json:"groups"`
}

type ListFilters struct {
	Status   string
	Platform string
	Type     string
	Group    string
	Search   string
}

type TestEvent struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Model    string `json:"model,omitempty"`
	Success  bool   `json:"success,omitempty"`
	Error    string `json:"error,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
	MIMEType string `json:"mime_type,omitempty"`
}

type StreamResult struct {
	ModelID      string
	ResponseText string
	ImageCount   int
	HadEvent     bool
}

type DeleteResult struct {
	AccountID int64  `json:"account_id"`
	Name      string `json:"name"`
	Result    string `json:"result"`
	Error     string `json:"error,omitempty"`
}

type AccountTestResult struct {
	AccountID         int64         `json:"account_id"`
	Name              string        `json:"name"`
	Platform          string        `json:"platform"`
	Type              string        `json:"type"`
	ModelID           string        `json:"model_id"`
	Result            string        `json:"result"`
	Latency           time.Duration `json:"latency"`
	Error             string        `json:"error,omitempty"`
	ResponseText      string        `json:"response_text,omitempty"`
	SkippedReason     string        `json:"skipped_reason,omitempty"`
	StatusUpdated     bool          `json:"status_updated,omitempty"`
	StatusUpdateError string        `json:"status_update_error,omitempty"`
}

type CleanupRunResult struct {
	Accounts []Account      `json:"accounts"`
	Results  []DeleteResult `json:"results,omitempty"`
	Matched  int            `json:"matched"`
	Deleted  int            `json:"deleted"`
	Failed   int            `json:"failed"`
	DryRun   bool           `json:"dry_run"`
}

type TestRunResult struct {
	Accounts []Account           `json:"accounts"`
	Results  []AccountTestResult `json:"results,omitempty"`
	Matched  int                 `json:"matched"`
	Tested   int                 `json:"tested"`
	Passed   int                 `json:"passed"`
	Failed   int                 `json:"failed"`
	Skipped  int                 `json:"skipped"`
	DryRun   bool                `json:"dry_run"`
}

type SingleTestOptions struct {
	Model        string
	TotalTimeout time.Duration
	IdleTimeout  time.Duration
}

type OperationHooks struct {
	OnCleanupListed func([]Account)
	OnDeleteResult  func(DeleteResult)
	OnTestListed    func([]Account)
	OnBatchStart    func(batchIndex, totalBatches, batchSize int)
	OnBatchComplete func(batchIndex, totalBatches int, results []AccountTestResult)
	OnTestResult    func(AccountTestResult)
	OnMessage       func(string)
}

type JobSnapshot struct {
	ID            string              `json:"id"`
	Kind          string              `json:"kind"`
	Status        string              `json:"status"`
	Message       string              `json:"message,omitempty"`
	CreatedAt     time.Time           `json:"created_at"`
	StartedAt     *time.Time          `json:"started_at,omitempty"`
	FinishedAt    *time.Time          `json:"finished_at,omitempty"`
	Total         int                 `json:"total"`
	Completed     int                 `json:"completed"`
	Success       int                 `json:"success"`
	Failed        int                 `json:"failed"`
	Skipped       int                 `json:"skipped"`
	DeleteResults []DeleteResult      `json:"delete_results,omitempty"`
	TestResults   []AccountTestResult `json:"test_results,omitempty"`
}

type JobEvent struct {
	Seq       int64       `json:"seq"`
	Type      string      `json:"type"`
	Timestamp time.Time   `json:"timestamp"`
	Message   string      `json:"message,omitempty"`
	Snapshot  JobSnapshot `json:"snapshot"`
	Data      any         `json:"data,omitempty"`
}
