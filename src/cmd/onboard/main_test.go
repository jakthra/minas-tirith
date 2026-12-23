package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minas-tirith/internal/configstore"
	"minas-tirith/internal/installer"
	"minas-tirith/internal/provider"
)

// outcome is the JSON result shape the tests read back.
type outcome struct {
	OK         bool   `json:"ok"`
	Project    string `json:"project"`
	Repository string `json:"repository"`
	WebhookURL string `json:"webhookUrl"`
	WebhookID  int64  `json:"webhookId"`
	Code       string `json:"code"`
	Message    string `json:"message"`
}

// requestJSON builds a valid request document with configPath and the
// given overrides.
func requestJSON(t *testing.T, configPath, token string, overrides map[string]string) string {
	t.Helper()
	doc := map[string]string{
		"provider":      "forgejo",
		"repository":    "acme/widgets",
		"forgejoUrl":    "http://forgejo.test:3000",
		"listenerUrl":   "http://listener.test:9797",
		"watchedConfig": configPath,
		"token":         token,
	}
	for key, value := range overrides {
		doc[key] = value
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// execute runs the command over stdin and returns its stdout and error.
// The provider client factory is replaced by one returning fake.
func execute(t *testing.T, fake *provider.Fake, stdin string) (string, error) {
	t.Helper()
	return executeWithProvider(t, stdin, func(providerName, _, _ string) (provider.Client, error) {
		if providerName != "forgejo" {
			t.Errorf("provider = %q", providerName)
		}
		return fake, nil
	})
}

func executeWithProvider(t *testing.T, stdin string,
	newProvider func(providerName, baseURL, token string) (provider.Client, error)) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := newRootCmdWithProvider(strings.NewReader(stdin), &out, newProvider)
	cmd.SetArgs(nil)
	err := cmd.Execute()
	return out.String(), err
}

// decode reads the one JSON result the command wrote.
func decode(t *testing.T, stdout string) outcome {
	t.Helper()
	var got outcome
	decoder := json.NewDecoder(strings.NewReader(stdout))
	if err := decoder.Decode(&got); err != nil {
		t.Fatalf("decode result %q: %v", stdout, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		t.Fatalf("stdout holds more than one JSON result: %q", stdout)
	}
	return got
}

func TestOnboardAddsRepository(t *testing.T) {
	fake := provider.NewFake()
	fake.SeedFiles("acme/widgets", "main", nil)
	configPath := filepath.Join(t.TempDir(), "watched.yaml")

	stdout, err := execute(t, fake, requestJSON(t, configPath, "s3cret-token", nil))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	got := decode(t, stdout)
	wantURL := "http://listener.test:9797/v1/widgets/webhooks/forgejo"
	if !got.OK || got.Project != "widgets" || got.Repository != "acme/widgets" ||
		got.WebhookURL != wantURL || got.WebhookID == 0 {
		t.Errorf("result = %+v", got)
	}
	if got.Code != "" || got.Message != "" {
		t.Errorf("success result carries a failure: %+v", got)
	}

	calls := fake.WebhookCalls()
	if len(calls) != 1 || calls[0].Repo != "acme/widgets" || calls[0].TargetURL != wantURL {
		t.Errorf("webhook calls = %+v", calls)
	}
	repos, readErr := configstore.NewFile(configPath).Repositories()
	if readErr != nil {
		t.Fatalf("read config: %v", readErr)
	}
	if len(repos) != 1 || repos[0].Project != "widgets" || repos[0].Token != "s3cret-token" ||
		repos[0].Secret != calls[0].Secret || repos[0].URL != "http://forgejo.test:3000/acme/widgets" {
		t.Errorf("config entries = %+v", repos)
	}
	for _, secret := range []string{"s3cret-token", calls[0].Secret} {
		if strings.Contains(stdout, secret) {
			t.Errorf("stdout leaks %q:\n%s", secret, stdout)
		}
	}
}

func TestOnboardValidationFailure(t *testing.T) {
	tests := []struct {
		name      string
		request   string
		wantInMsg string
	}{
		{
			name:      "missing token",
			request:   `{"provider":"forgejo","repository":"acme/widgets","forgejoUrl":"http://forgejo.test:3000","listenerUrl":"http://listener.test:9797","watchedConfig":"/tmp/watched.yaml"}`,
			wantInMsg: "access token",
		},
		{
			name:      "invalid repository",
			request:   `{"provider":"forgejo","repository":"widgets","forgejoUrl":"http://forgejo.test:3000","listenerUrl":"http://listener.test:9797","watchedConfig":"/tmp/watched.yaml","token":"tok"}`,
			wantInMsg: "owner/name",
		},
		{
			name:      "unsupported provider",
			request:   `{"provider":"gitlab","repository":"acme/widgets","forgejoUrl":"http://forgejo.test:3000","listenerUrl":"http://listener.test:9797","watchedConfig":"/tmp/watched.yaml","token":"tok"}`,
			wantInMsg: "unsupported provider",
		},
		{
			name:      "relative listener url",
			request:   `{"provider":"forgejo","repository":"acme/widgets","forgejoUrl":"http://forgejo.test:3000","listenerUrl":"listener.test","watchedConfig":"/tmp/watched.yaml","token":"tok"}`,
			wantInMsg: "invalid listener url",
		},
		{
			name:      "invalid json",
			request:   `{"provider":`,
			wantInMsg: "invalid JSON",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := provider.NewFake()
			fake.SeedFiles("acme/widgets", "main", nil)
			stdout, err := execute(t, fake, tt.request)
			if err == nil {
				t.Fatal("Execute succeeded, want a validation failure")
			}
			got := decode(t, stdout)
			if got.OK || got.Code != codeValidation || !strings.Contains(got.Message, tt.wantInMsg) {
				t.Errorf("result = %+v, want validation mentioning %q", got, tt.wantInMsg)
			}
			if len(fake.WebhookCalls()) != 0 {
				t.Error("webhook created for an invalid request")
			}
		})
	}
}

func TestOnboardProviderFailure(t *testing.T) {
	fake := provider.NewFake() // repository not seeded: CreateWebhook fails
	configPath := filepath.Join(t.TempDir(), "watched.yaml")

	stdout, err := execute(t, fake, requestJSON(t, configPath, "tok", nil))
	if err == nil {
		t.Fatal("Execute succeeded, want a provider failure")
	}
	got := decode(t, stdout)
	if got.OK || got.Code != codeProvider || !strings.Contains(got.Message, "no config entry written") {
		t.Errorf("result = %+v, want a provider failure", got)
	}
	if _, statErr := os.Stat(configPath); !os.IsNotExist(statErr) {
		t.Error("config written after a provider failure")
	}
}

func TestOnboardAlreadyWatched(t *testing.T) {
	fake := provider.NewFake()
	fake.SeedFiles("acme/widgets", "main", nil)
	configPath := filepath.Join(t.TempDir(), "watched.yaml")
	if err := configstore.NewFile(configPath).AddOrUpdate(configstore.Repository{
		Project: "widgets", Secret: "existing-secret",
	}); err != nil {
		t.Fatal(err)
	}
	before, readErr := os.ReadFile(configPath)
	if readErr != nil {
		t.Fatal(readErr)
	}

	stdout, err := execute(t, fake, requestJSON(t, configPath, "tok", nil))
	if err == nil {
		t.Fatal("Execute succeeded, want an already-watched result")
	}
	got := decode(t, stdout)
	if got.OK || got.Code != codeAlreadyWatched || !strings.Contains(got.Message, "already watched") {
		t.Errorf("result = %+v, want an already-watched result", got)
	}
	if len(fake.WebhookCalls()) != 0 {
		t.Error("webhook created for an already watched repository")
	}
	after, readErr := os.ReadFile(configPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(after) != string(before) {
		t.Error("config changed for an already watched repository")
	}
}

func TestOnboardConfigReadFailure(t *testing.T) {
	fake := provider.NewFake()
	fake.SeedFiles("acme/widgets", "main", nil)
	// A directory cannot be read as a config file.
	stdout, err := execute(t, fake, requestJSON(t, t.TempDir(), "tok", nil))
	if err == nil {
		t.Fatal("Execute succeeded, want a config failure")
	}
	got := decode(t, stdout)
	if got.OK || got.Code != codeConfig {
		t.Errorf("result = %+v, want a config failure", got)
	}
	if len(fake.WebhookCalls()) != 0 {
		t.Error("webhook created before reading the config")
	}
}

func TestOnboardNeverEchoesToken(t *testing.T) {
	const token = "super-secret-token"
	stdout, err := executeWithProvider(t, requestJSON(t, filepath.Join(t.TempDir(), "watched.yaml"), token, nil),
		func(_, _, _ string) (provider.Client, error) {
			return nil, fmt.Errorf("provider rejected token %s", token)
		})
	if err == nil {
		t.Fatal("Execute succeeded, want a provider failure")
	}
	if strings.Contains(stdout, token) {
		t.Errorf("stdout leaks the token:\n%s", stdout)
	}
	got := decode(t, stdout)
	if got.Code != codeProvider || !strings.Contains(got.Message, "[redacted]") {
		t.Errorf("result = %+v, want a redacted provider failure", got)
	}
}

func TestOnboardRejectsArguments(t *testing.T) {
	fake := provider.NewFake()
	var out bytes.Buffer
	cmd := newRootCmdWithProvider(strings.NewReader(requestJSON(t, "unused.yaml", "tok", nil)), &out,
		func(string, string, string) (provider.Client, error) { return fake, nil })
	cmd.SetArgs([]string{"extra"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("Execute with a positional argument succeeded, want an error")
	}
}

func TestFailureResultMapsCodes(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "duplicate", err: fmt.Errorf("%w: x", installer.ErrAlreadyWatched), want: codeAlreadyWatched},
		{name: "provider error", err: &installer.ProviderError{Message: "boom"}, want: codeProvider},
		{name: "config error", err: &installer.ConfigError{ConfigPath: "w.yaml"}, want: codeConfig},
		{name: "unknown", err: errors.New("boom"), want: codeInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := failureResult("", tt.err).Code; got != tt.want {
				t.Errorf("code = %q, want %q", got, tt.want)
			}
		})
	}
}
