// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package cmd implements the Cobra CLI commands for apikeyscan.
package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/joho/godotenv"
	"github.com/spf13/cobra"
	"golang.org/x/oauth2/google"
)

const auditGroupID = "audit"

var (
	projectFlag string
	jsonOutput  bool
)

var rootCmd = &cobra.Command{
	Use:   "apikeyscan",
	Short: "A tool to scan and list Google Cloud API keys",
	Long: `apikeyscan audits your Google Cloud project for API keys.
It surfaces keys that are completely unrestricted, allowing you to
identify and secure potential vulnerabilities in your infrastructure.`,
	Example: `  # List all API keys in the active project (unrestricted keys first)
  apikeyscan list

  # Inspect restrictions for a specific key
  apikeyscan details my-api-key

  # Output deterministic JSON for scripts or AI agents
  apikeyscan list --json`,
}

// Execute adds all child commands to the root command and sets flags appropriately.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func init() {
	rootCmd.AddGroup(&cobra.Group{
		ID:    auditGroupID,
		Title: "Audit Commands:",
	})
	rootCmd.PersistentFlags().StringVarP(&projectFlag, "project", "p", "", "Google Cloud Project ID")
	rootCmd.PersistentFlags().BoolVar(&jsonOutput, "json", false, "Output results in deterministic JSON format (Agent-friendly)")
}

func resolveProjectID(ctx context.Context) (string, error) {
	// 1. Check explicit --project flag.
	if projectFlag != "" {
		return projectFlag, nil
	}

	// 2. Check existing environment variable.
	if project := os.Getenv("GOOGLE_CLOUD_PROJECT"); project != "" {
		return project, nil
	}

	// 3. Load ~/.env (ignore errors if the file does not exist) and re-check env.
	if homeDir, err := os.UserHomeDir(); err == nil {
		envPath := filepath.Join(homeDir, ".env")
		_ = godotenv.Load(envPath)
	}
	if project := os.Getenv("GOOGLE_CLOUD_PROJECT"); project != "" {
		return project, nil
	}

	// 4. Fallback to Application Default Credentials (ADC).
	creds, err := google.FindDefaultCredentials(ctx, "https://www.googleapis.com/auth/cloud-platform")
	if err != nil {
		return "", fmt.Errorf("finding default credentials: %w", err)
	}
	if creds.ProjectID != "" {
		return creds.ProjectID, nil
	}
	if quotaProject := extractQuotaProjectID(creds.JSON); quotaProject != "" {
		return quotaProject, nil
	}
	return "", fmt.Errorf("could not determine project ID from credentials: specify --project, GOOGLE_CLOUD_PROJECT, or ~/.env")
}

// extractQuotaProjectID extracts "quota_project_id" from authorized_user ADC JSON
// when google.Credentials.ProjectID is empty.
func extractQuotaProjectID(rawJSON []byte) string {
	if len(rawJSON) == 0 {
		return ""
	}
	var parsed struct {
		QuotaProjectID string `json:"quota_project_id"`
	}
	if err := json.Unmarshal(rawJSON, &parsed); err != nil {
		return ""
	}
	return strings.TrimSpace(parsed.QuotaProjectID)
}

func formatAPIError(err error, projectID string) error {
	if err == nil {
		return nil
	}
	errStr := err.Error()
	if strings.Contains(errStr, "API Keys API has not been used") || strings.Contains(errStr, "SERVICE_DISABLED") {
		return fmt.Errorf(
			"the API Keys API is disabled for project %q; enable it with:\n  gcloud services enable apikeys.googleapis.com --project=%s\nor visit: https://console.developers.google.com/apis/api/apikeys.googleapis.com/overview?project=%s",
			projectID, projectID, projectID,
		)
	}
	if strings.Contains(errStr, "PermissionDenied") {
		return fmt.Errorf(
			"permission denied accessing API Keys for project %q: ensure you have the roles/serviceusage.apiKeysViewer role",
			projectID,
		)
	}
	return err
}

// truncateKey masks the middle of an API key string unless it is too short to mask.
func truncateKey(rawKey string) string {
	if len(rawKey) <= 12 {
		return rawKey
	}
	return rawKey[:6] + "..." + rawKey[len(rawKey)-5:]
}

// truncateDisplay shortens s to at most maxRunes runes, appending "..." when truncated.
func truncateDisplay(s string, maxRunes int) string {
	if maxRunes <= 3 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxRunes-3]) + "..."
}

func writeJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return fmt.Errorf("encoding json: %w", err)
	}
	return nil
}

// errWriter captures the first write error across a sequence of formatted writes.
type errWriter struct {
	w   io.Writer
	err error
}

func (ew *errWriter) printf(format string, args ...any) {
	if ew.err != nil {
		return
	}
	_, ew.err = fmt.Fprintf(ew.w, format, args...)
}

func (ew *errWriter) println(args ...any) {
	if ew.err != nil {
		return
	}
	_, ew.err = fmt.Fprintln(ew.w, args...)
}

func (ew *errWriter) print(args ...any) {
	if ew.err != nil {
		return
	}
	_, ew.err = fmt.Fprint(ew.w, args...)
}
