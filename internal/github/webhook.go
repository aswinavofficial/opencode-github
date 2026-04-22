package github

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	gogithub "github.com/google/go-github/v62/github"

	"github.com/aswinavofficial/opencode-github/internal/opencode"
)

// Handler routes incoming GitHub webhook events to the correct handler.
type Handler struct {
	webhookSecret []byte
	appTransport  *AppTransport
	runner        *opencode.Runner
}

// NewHandler creates a new webhook Handler.
func NewHandler(webhookSecret []byte, appTransport *AppTransport, runner *opencode.Runner) *Handler {
	return &Handler{
		webhookSecret: webhookSecret,
		appTransport:  appTransport,
		runner:        runner,
	}
}

// ServeHTTP is the HTTP handler entry-point for all GitHub webhook events.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 10<<20)) // 10 MB max
	if err != nil {
		http.Error(w, "reading body", http.StatusBadRequest)
		return
	}

	if err := gogithub.ValidateSignature(r.Header.Get("X-Hub-Signature-256"), body, h.webhookSecret); err != nil {
		slog.Warn("invalid webhook signature", "error", err)
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}

	eventType := r.Header.Get("X-GitHub-Event")
	slog.Info("received webhook event", "type", eventType)

	// Acknowledge quickly; handle asynchronously using a detached context so
	// that cancellation of the HTTP request context does not abort processing.
	w.WriteHeader(http.StatusAccepted)
	go h.dispatch(context.Background(), eventType, body)
}

func (h *Handler) dispatch(ctx context.Context, eventType string, body []byte) {
	switch eventType {
	case "pull_request":
		h.handlePullRequest(ctx, body)
	case "issue_comment":
		h.handleIssueComment(ctx, body)
	case "pull_request_review_comment":
		h.handlePRReviewComment(ctx, body)
	case "issues":
		h.handleIssues(ctx, body)
	default:
		slog.Debug("ignoring unhandled event type", "type", eventType)
	}
}

// handlePullRequest reviews PRs when they are opened or synchronised.
func (h *Handler) handlePullRequest(ctx context.Context, body []byte) {
	var event gogithub.PullRequestEvent
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&event); err != nil {
		slog.Error("decoding pull_request event", "error", err)
		return
	}

	action := event.GetAction()
	if action != "opened" && action != "synchronize" && action != "reopened" {
		return
	}

	pr := event.GetPullRequest()
	repo := event.GetRepo()
	owner := repo.GetOwner().GetLogin()
	repoName := repo.GetName()
	prNumber := pr.GetNumber()

	slog.Info("reviewing PR", "owner", owner, "repo", repoName, "pr", prNumber, "action", action)

	client, err := h.clientForInstallation(ctx, event.GetInstallation().GetID())
	if err != nil {
		slog.Error("creating installation client", "error", err)
		return
	}

	// Fetch the PR diff.
	diff, err := fetchPRDiff(ctx, client, owner, repoName, prNumber)
	if err != nil {
		slog.Error("fetching PR diff", "error", err)
		return
	}

	prompt := buildReviewPrompt(pr.GetTitle(), pr.GetBody(), diff)
	result, err := h.runner.Run(ctx, prompt)
	if err != nil {
		slog.Error("running opencode review", "error", err)
		return
	}

	if err := postPRReview(ctx, client, owner, repoName, prNumber, pr.GetHead().GetSHA(), result); err != nil {
		slog.Error("posting PR review", "error", err)
	}
}

// handleIssueComment responds to /opencode or /oc commands in issue/PR comments.
func (h *Handler) handleIssueComment(ctx context.Context, body []byte) {
	var event gogithub.IssueCommentEvent
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&event); err != nil {
		slog.Error("decoding issue_comment event", "error", err)
		return
	}

	if event.GetAction() != "created" {
		return
	}

	comment := event.GetComment().GetBody()
	if !isOpenCodeCommand(comment) {
		return
	}

	task := extractCommand(comment)
	repo := event.GetRepo()
	owner := repo.GetOwner().GetLogin()
	repoName := repo.GetName()
	issueNumber := event.GetIssue().GetNumber()

	slog.Info("running opencode command", "owner", owner, "repo", repoName, "issue", issueNumber, "task", task)

	client, err := h.clientForInstallation(ctx, event.GetInstallation().GetID())
	if err != nil {
		slog.Error("creating installation client", "error", err)
		return
	}

	// Post a "thinking" acknowledgement.
	ack := "🤖 **opencode** is working on your request…"
	if _, _, err := client.Issues.CreateComment(ctx, owner, repoName, issueNumber,
		&gogithub.IssueComment{Body: &ack}); err != nil {
		slog.Warn("posting acknowledgement comment", "error", err)
	}

	result, err := h.runner.Run(ctx, task)
	if err != nil {
		errMsg := fmt.Sprintf("❌ opencode encountered an error: %v", err)
		_, _, _ = client.Issues.CreateComment(ctx, owner, repoName, issueNumber,
			&gogithub.IssueComment{Body: &errMsg})
		return
	}

	response := fmt.Sprintf("🤖 **opencode** response:\n\n%s", result)
	if _, _, err := client.Issues.CreateComment(ctx, owner, repoName, issueNumber,
		&gogithub.IssueComment{Body: &response}); err != nil {
		slog.Error("posting opencode response", "error", err)
	}
}

// handlePRReviewComment handles /opencode commands in PR review threads.
func (h *Handler) handlePRReviewComment(ctx context.Context, body []byte) {
	var event gogithub.PullRequestReviewCommentEvent
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&event); err != nil {
		slog.Error("decoding pull_request_review_comment event", "error", err)
		return
	}

	if event.GetAction() != "created" {
		return
	}

	comment := event.GetComment().GetBody()
	if !isOpenCodeCommand(comment) {
		return
	}

	// Delegate to issue comment handler by re-using issue number from PR.
	// GitHub PR review comment events include a pull_request reference.
	// We respond as a regular issue comment for simplicity.
	repo := event.GetRepo()
	owner := repo.GetOwner().GetLogin()
	repoName := repo.GetName()
	prNumber := event.GetPullRequest().GetNumber()
	task := extractCommand(comment)

	client, err := h.clientForInstallation(ctx, event.GetInstallation().GetID())
	if err != nil {
		slog.Error("creating installation client", "error", err)
		return
	}

	result, err := h.runner.Run(ctx, task)
	if err != nil {
		errMsg := fmt.Sprintf("❌ opencode encountered an error: %v", err)
		_, _, _ = client.Issues.CreateComment(ctx, owner, repoName, prNumber,
			&gogithub.IssueComment{Body: &errMsg})
		return
	}

	response := fmt.Sprintf("🤖 **opencode** response:\n\n%s", result)
	_, _, _ = client.Issues.CreateComment(ctx, owner, repoName, prNumber,
		&gogithub.IssueComment{Body: &response})
}

// handleIssues triages new issues automatically.
func (h *Handler) handleIssues(ctx context.Context, body []byte) {
	var event gogithub.IssuesEvent
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&event); err != nil {
		slog.Error("decoding issues event", "error", err)
		return
	}

	if event.GetAction() != "opened" {
		return
	}

	issue := event.GetIssue()
	repo := event.GetRepo()
	owner := repo.GetOwner().GetLogin()
	repoName := repo.GetName()
	issueNumber := issue.GetNumber()

	slog.Info("triaging issue", "owner", owner, "repo", repoName, "issue", issueNumber)

	client, err := h.clientForInstallation(ctx, event.GetInstallation().GetID())
	if err != nil {
		slog.Error("creating installation client", "error", err)
		return
	}

	prompt := buildTriagePrompt(issue.GetTitle(), issue.GetBody())
	result, err := h.runner.Run(ctx, prompt)
	if err != nil {
		slog.Error("running opencode triage", "error", err)
		return
	}

	comment := fmt.Sprintf("🤖 **opencode** triage:\n\n%s", result)
	if _, _, err := client.Issues.CreateComment(ctx, owner, repoName, issueNumber,
		&gogithub.IssueComment{Body: &comment}); err != nil {
		slog.Error("posting triage comment", "error", err)
	}
}

// clientForInstallation returns a GitHub client authenticated for the given
// installation ID.
func (h *Handler) clientForInstallation(ctx context.Context, installationID int64) (*gogithub.Client, error) {
	return InstallationClient(ctx, h.appTransport, installationID)
}

// fetchPRDiff retrieves the unified diff for a pull request.
func fetchPRDiff(ctx context.Context, client *gogithub.Client, owner, repo string, prNumber int) (string, error) {
	opts := &gogithub.ListOptions{PerPage: 100}
	var allFiles []*gogithub.CommitFile
	for {
		files, resp, err := client.PullRequests.ListFiles(ctx, owner, repo, prNumber, opts)
		if err != nil {
			return "", err
		}
		allFiles = append(allFiles, files...)
		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}

	var sb strings.Builder
	for _, f := range allFiles {
		fmt.Fprintf(&sb, "--- %s\n", f.GetFilename())
		sb.WriteString(f.GetPatch())
		sb.WriteString("\n")
	}
	return sb.String(), nil
}

// postPRReview posts the AI-generated review as a GitHub PR review.
func postPRReview(ctx context.Context, client *gogithub.Client, owner, repo string, prNumber int, commitSHA, body string) error {
	event := "COMMENT"
	_, _, err := client.PullRequests.CreateReview(ctx, owner, repo, prNumber,
		&gogithub.PullRequestReviewRequest{
			CommitID: &commitSHA,
			Body:     &body,
			Event:    &event,
		})
	return err
}

// isOpenCodeCommand returns true if the comment starts with /opencode or /oc.
func isOpenCodeCommand(comment string) bool {
	trimmed := strings.TrimSpace(comment)
	return strings.HasPrefix(trimmed, "/opencode") || strings.HasPrefix(trimmed, "/oc")
}

// extractCommand returns the task text after the command trigger.
func extractCommand(comment string) string {
	trimmed := strings.TrimSpace(comment)
	for _, prefix := range []string{"/opencode ", "/oc "} {
		if strings.HasPrefix(trimmed, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
		}
	}
	// Command without a task – return the full comment so the AI can decide.
	return trimmed
}

// buildReviewPrompt constructs the AI prompt for reviewing a pull request.
func buildReviewPrompt(title, description, diff string) string {
	var sb strings.Builder
	sb.WriteString("You are an expert code reviewer. Review the following pull request and provide:\n")
	sb.WriteString("1. A concise overall summary\n")
	sb.WriteString("2. Notable issues (bugs, security, performance)\n")
	sb.WriteString("3. Suggestions for improvement\n")
	sb.WriteString("4. Positive feedback where applicable\n\n")

	sb.WriteString("## Pull Request\n")
	fmt.Fprintf(&sb, "**Title**: %s\n\n", title)
	if description != "" {
		fmt.Fprintf(&sb, "**Description**:\n%s\n\n", description)
	}
	sb.WriteString("## Diff\n```diff\n")
	sb.WriteString(diff)
	sb.WriteString("\n```\n")

	return sb.String()
}

// buildTriagePrompt constructs the AI prompt for triaging a GitHub issue.
func buildTriagePrompt(title, body string) string {
	var sb strings.Builder
	sb.WriteString("You are a helpful project maintainer. Triage the following GitHub issue:\n")
	sb.WriteString("1. Summarise the issue in one sentence\n")
	sb.WriteString("2. Classify it as: bug, feature-request, question, documentation, or other\n")
	sb.WriteString("3. Suggest relevant labels\n")
	sb.WriteString("4. If it is a bug, ask for any missing reproduction information\n\n")

	fmt.Fprintf(&sb, "**Issue title**: %s\n\n", title)
	if body != "" {
		fmt.Fprintf(&sb, "**Issue body**:\n%s\n", body)
	}
	return sb.String()
}
