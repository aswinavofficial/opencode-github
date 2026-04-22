// Package opencode wraps the opencode CLI (or a direct LLM API) so that other
// packages can request AI completions without caring about the underlying
// implementation.
package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
)

// Provider selects the AI back-end used by the runner.
type Provider string

const (
	ProviderOpenCode  Provider = "opencode"
	ProviderOpenAI    Provider = "openai"
	ProviderAnthropic Provider = "anthropic"
)

// Runner executes AI completions using the configured provider.
type Runner struct {
	provider    Provider
	model       string
	apiKey      string
	openCodeBin string
	httpClient  *http.Client
}

// Config holds the options for creating a Runner.
type Config struct {
	Provider    Provider
	Model       string
	APIKey      string
	OpenCodeBin string
}

// NewRunner creates a new Runner.
func NewRunner(cfg Config) *Runner {
	if cfg.OpenCodeBin == "" {
		cfg.OpenCodeBin = "opencode"
	}
	if cfg.Provider == "" {
		cfg.Provider = ProviderOpenCode
	}
	return &Runner{
		provider:    cfg.Provider,
		model:       cfg.Model,
		apiKey:      cfg.APIKey,
		openCodeBin: cfg.OpenCodeBin,
		httpClient:  &http.Client{},
	}
}

// Run executes the given prompt and returns the text response.
func (r *Runner) Run(ctx context.Context, prompt string) (string, error) {
	switch r.provider {
	case ProviderOpenCode:
		return r.runOpenCode(ctx, prompt)
	case ProviderOpenAI:
		return r.runOpenAI(ctx, prompt)
	case ProviderAnthropic:
		return r.runAnthropic(ctx, prompt)
	default:
		return r.runOpenCode(ctx, prompt)
	}
}

// runOpenCode invokes the opencode CLI in non-interactive (headless) mode.
// opencode supports: opencode run -p "<prompt>" [--model <model>]
func (r *Runner) runOpenCode(ctx context.Context, prompt string) (string, error) {
	args := []string{"run", "-p", prompt}
	if r.model != "" {
		args = append(args, "--model", r.model)
	}

	cmd := exec.CommandContext(ctx, r.openCodeBin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("opencode exited with error: %w\nstderr: %s", err, stderr.String())
	}

	return strings.TrimSpace(stdout.String()), nil
}

// runOpenAI calls the OpenAI Chat Completions API directly.
func (r *Runner) runOpenAI(ctx context.Context, prompt string) (string, error) {
	model := r.model
	if model == "" {
		model = "gpt-4o"
	}

	reqBody, err := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
	})
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.openai.com/v1/chat/completions",
		bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+r.apiKey)

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("OpenAI API error %d: %s", resp.StatusCode, respBody)
	}

	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", err
	}
	if len(result.Choices) == 0 {
		return "", fmt.Errorf("OpenAI returned no choices")
	}
	return strings.TrimSpace(result.Choices[0].Message.Content), nil
}

// runAnthropic calls the Anthropic Messages API directly.
func (r *Runner) runAnthropic(ctx context.Context, prompt string) (string, error) {
	model := r.model
	if model == "" {
		model = "claude-opus-4-5"
	}

	reqBody, err := json.Marshal(map[string]any{
		"model":      model,
		"max_tokens": 4096,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
	})
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.anthropic.com/v1/messages",
		bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", r.apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Anthropic API error %d: %s", resp.StatusCode, respBody)
	}

	var result struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", err
	}
	if len(result.Content) == 0 {
		return "", fmt.Errorf("Anthropic returned no content")
	}
	return strings.TrimSpace(result.Content[0].Text), nil
}
