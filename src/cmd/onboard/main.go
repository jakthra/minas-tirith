// Command onboard adds one watched repository from a machine-readable
// JSON request. It is the non-interactive counterpart of cmd/install,
// bundled with the web UI so the operator page can onboard a repository
// without a terminal or a Go toolchain.
//
// The command reads one JSON request from stdin — including the
// repository access token, which therefore never appears in argv or the
// environment — and writes exactly one JSON result to stdout. It reuses
// internal/installer.Onboard unchanged: generated webhook secret,
// provider webhook first, atomic config write second, and duplicate
// detection before either side effect. A failure writes a result with a
// stable code and exits non-zero; the token is never echoed.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"minas-tirith/internal/config"
	"minas-tirith/internal/installer"
	"minas-tirith/internal/provider"
)

// maxRequestBytes bounds the JSON request read from stdin. A realistic
// request names a repository, two URLs, a config path, and a token; the
// limit only protects against an endless stream.
const maxRequestBytes = 1 << 20

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := newRootCmd(os.Stdin, os.Stdout).ExecuteContext(ctx); err != nil {
		os.Exit(1)
	}
}

// newRootCmd builds the onboard command over the standard request and
// result streams.
func newRootCmd(stdin io.Reader, stdout io.Writer) *cobra.Command {
	return newRootCmdWithProvider(stdin, stdout, nil)
}

// newRootCmdWithProvider builds the command over the given provider
// client factory; nil uses the real Forgejo client, tests inject
// provider.Fake.
func newRootCmdWithProvider(stdin io.Reader, stdout io.Writer,
	newProvider func(providerName, baseURL, token string) (provider.Client, error)) *cobra.Command {

	return &cobra.Command{
		Use:   "onboard",
		Short: "Add a watched repository from a JSON request",
		Long: `Add a watched repository from one JSON document on stdin.

The request names the provider, the repository as owner/name, the
Forgejo base URL, the listener base URL, the watched-repositories config
file, and the repository's access token:

  {"provider":"forgejo","repository":"owner/name",
   "forgejoUrl":"https://forgejo.example.com",
   "listenerUrl":"https://listener.example.com",
   "watchedConfig":"/path/to/watched.yaml","token":"repo-access-token"}

The command creates the provider webhook with a freshly generated
secret and writes the repository to the watched config, as cmd/install
does interactively. It writes exactly one JSON result to stdout and
exits non-zero on failure; the token is never echoed.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			res := onboard(cmd.Context(), stdin, newProvider)
			if err := json.NewEncoder(stdout).Encode(res); err != nil {
				return fmt.Errorf("write result: %w", err)
			}
			if !res.OK {
				return errors.New(res.Message)
			}
			return nil
		},
		SilenceUsage:  true,
		SilenceErrors: true,
	}
}

// request is the JSON document read from stdin.
type request struct {
	Provider      string `json:"provider"`
	Repository    string `json:"repository"`
	ForgejoURL    string `json:"forgejoUrl"`
	ListenerURL   string `json:"listenerUrl"`
	WatchedConfig string `json:"watchedConfig"`
	Token         string `json:"token"`
}

// result is the single JSON document written to stdout. Success and
// failure share one shape; the token and the generated secret have no
// field.
type result struct {
	OK         bool   `json:"ok"`
	Project    string `json:"project,omitempty"`
	Repository string `json:"repository,omitempty"`
	WebhookURL string `json:"webhookUrl,omitempty"`
	WebhookID  int64  `json:"webhookId,omitempty"`
	Code       string `json:"code,omitempty"`
	Message    string `json:"message,omitempty"`
}

// The failure codes the web UI renders differently.
const (
	codeValidation     = "validation"
	codeAlreadyWatched = "already_watched"
	codeProvider       = "provider"
	codeConfig         = "config"
	codeInternal       = "internal"
)

// onboard reads, validates, and applies one request.
func onboard(ctx context.Context, stdin io.Reader,
	newProvider func(providerName, baseURL, token string) (provider.Client, error)) result {

	req, failure := readRequest(stdin)
	if failure != nil {
		return *failure
	}

	res, err := installer.Onboard(ctx, installer.OnboardOptions{
		Options: installer.Options{
			In:         strings.NewReader(""),
			Out:        io.Discard,
			Provider:   req.Provider,
			Repository: req.Repository,
			Token:      req.Token,
		},
		ForgejoURL:    req.ForgejoURL,
		ListenerURL:   req.ListenerURL,
		ConfigPath:    req.WatchedConfig,
		WebhookEvents: config.DefaultWebhookEvents,
		NewProvider:   newProvider,
	})
	if err != nil {
		return failureResult(req.Token, err)
	}

	return result{
		OK:         true,
		Project:    res.Project,
		Repository: res.Repository,
		WebhookURL: res.WebhookURL,
		WebhookID:  res.WebhookID,
	}
}

// readRequest decodes and validates the request. A validation failure is
// returned as the result the command should write; a nil failure means
// the request is ready for Onboard.
func readRequest(stdin io.Reader) (*request, *result) {
	data, err := io.ReadAll(io.LimitReader(stdin, maxRequestBytes+1))
	if err != nil {
		return nil, fail(codeValidation, "could not read the request: %v", safeError(err))
	}
	if len(data) > maxRequestBytes {
		return nil, fail(codeValidation, "the request is too large")
	}

	var req request
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, fail(codeValidation, "invalid JSON request: %v", safeError(err))
	}
	req.Provider = strings.TrimSpace(req.Provider)
	req.Repository = strings.TrimSpace(req.Repository)
	req.ForgejoURL = strings.TrimSpace(req.ForgejoURL)
	req.ListenerURL = strings.TrimSpace(req.ListenerURL)
	req.WatchedConfig = strings.TrimSpace(req.WatchedConfig)
	req.Token = strings.TrimSpace(req.Token)

	if req.Provider == "" {
		return nil, fail(codeValidation, "provider is required")
	}
	if !slices.Contains(installer.Providers, req.Provider) {
		return nil, fail(codeValidation, "unsupported provider %q (supported: %s)",
			req.Provider, strings.Join(installer.Providers, ", "))
	}
	if err := installer.ValidateRepository(req.Repository); err != nil {
		return nil, fail(codeValidation, "%v", safeError(err))
	}
	if err := installer.ValidateToken(req.Token); err != nil {
		return nil, fail(codeValidation, "%v", safeError(err))
	}
	project, err := installer.Project(req.Repository)
	if err != nil {
		return nil, fail(codeValidation, "%v", safeError(err))
	}
	if _, err := installer.RepositoryURL(req.ForgejoURL, req.Repository); err != nil {
		return nil, fail(codeValidation, "%v", safeError(err))
	}
	if _, err := installer.WebhookURL(req.ListenerURL, project, req.Provider); err != nil {
		return nil, fail(codeValidation, "%v", safeError(err))
	}
	if req.WatchedConfig == "" {
		return nil, fail(codeValidation, "watched config path is required")
	}
	return &req, nil
}

// failureResult maps an Onboard error to a stable code and a message that
// never contains the submitted token.
func failureResult(token string, err error) result {
	code := codeInternal
	var providerErr *installer.ProviderError
	var configErr *installer.ConfigError
	switch {
	case errors.Is(err, installer.ErrAlreadyWatched):
		code = codeAlreadyWatched
	case errors.As(err, &providerErr):
		code = codeProvider
	case errors.As(err, &configErr):
		code = codeConfig
	}
	return *fail(code, "%s", redactToken(err.Error(), token))
}

// fail builds a failure result.
func fail(code, format string, args ...any) *result {
	return &result{Code: code, Message: fmt.Sprintf(format, args...)}
}

// safeError returns an error's text after dropping any surrounding
// quotes a decoder may have added, so messages stay storable.
func safeError(err error) string {
	return strings.TrimSpace(err.Error())
}

// redactToken removes every occurrence of token from text. The token
// should never reach a message, but a provider or helper error is out of
// this command's control, so the result is scrubbed defensively.
func redactToken(text, token string) string {
	if token == "" {
		return text
	}
	return strings.ReplaceAll(text, token, "[redacted]")
}
