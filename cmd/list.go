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

package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	apikeys "cloud.google.com/go/apikeys/apiv2"
	"cloud.google.com/go/apikeys/apiv2/apikeyspb"
	"github.com/spf13/cobra"
	"google.golang.org/api/iterator"
)

// APIKeySummary represents a single API key entry returned by the list command.
type APIKeySummary struct {
	Name             string `json:"name"`
	DisplayName      string `json:"displayName"`
	UID              string `json:"uid"`
	CreateTime       string `json:"createTime"`
	RestrictionsText string `json:"restrictions"`
	IsUnrestricted   bool   `json:"isUnrestricted"`
	KeyTruncated     string `json:"keyTruncated"`
}

var listCmd = &cobra.Command{
	Use:     "list",
	GroupID: auditGroupID,
	Short:   "List all API keys in the project",
	Long: `Scans your Google Cloud project for all API keys and lists them in a tabular format.
It highlights unrestricted keys so you can easily identify security risks.
In JSON mode, it provides a deterministic output suitable for parsing by automated agents or jq.`,
	Example: `  # List all keys using Application Default Credentials
  apikeyscan list

  # List keys for a specific project
  apikeyscan list --project=my-project-id

  # Output as JSON for agent/script parsing
  apikeyscan list --json`,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		projectID, err := resolveProjectID(ctx)
		if err != nil {
			return err
		}

		client, err := apikeys.NewClient(ctx)
		if err != nil {
			return fmt.Errorf("creating apikeys client: %w", err)
		}
		defer func() {
			if closeErr := client.Close(); closeErr != nil && !jsonOutput {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: closing apikeys client: %v\n", closeErr)
			}
		}()

		parent := fmt.Sprintf("projects/%s/locations/global", projectID)
		req := &apikeyspb.ListKeysRequest{Parent: parent}

		var keys []*apikeyspb.Key
		it := client.ListKeys(ctx, req)
		for {
			key, err := it.Next()
			if errors.Is(err, iterator.Done) {
				break
			}
			if err != nil {
				return formatAPIError(err, projectID)
			}
			keys = append(keys, key)
		}

		sortKeys(keys)

		summaries := make([]APIKeySummary, 0, len(keys))
		for _, key := range keys {
			truncatedKey := fetchTruncatedKey(ctx, cmd.ErrOrStderr(), client, key.Name)

			displayName := key.DisplayName
			if displayName == "" {
				parts := strings.Split(key.Name, "/")
				displayName = parts[len(parts)-1]
			}

			summaries = append(summaries, APIKeySummary{
				Name:             key.Name,
				DisplayName:      displayName,
				UID:              key.Uid,
				CreateTime:       key.CreateTime.AsTime().Format(time.RFC3339),
				RestrictionsText: restrictionsText(key),
				IsUnrestricted:   isUnrestrictedAPI(key),
				KeyTruncated:     truncatedKey,
			})
		}

		if jsonOutput {
			return writeJSON(cmd.OutOrStdout(), summaries)
		}

		return printKeyTable(cmd.OutOrStdout(), projectID, summaries)
	},
}

func init() {
	rootCmd.AddCommand(listCmd)
}

func fetchTruncatedKey(ctx context.Context, errOut io.Writer, client *apikeys.Client, keyName string) string {
	resp, err := client.GetKeyString(ctx, &apikeyspb.GetKeyStringRequest{Name: keyName})
	if err != nil {
		if !jsonOutput {
			_, _ = fmt.Fprintf(errOut, "warning: failed to get string for key %q: %v\n", keyName, err)
		}
		return "ERROR"
	}
	return truncateKey(resp.KeyString)
}

func sortKeys(keys []*apikeyspb.Key) {
	// Sort keys: unrestricted first, then oldest creation date first.
	sort.Slice(keys, func(i, j int) bool {
		iUnrestricted := isUnrestrictedAPI(keys[i])
		jUnrestricted := isUnrestrictedAPI(keys[j])
		if iUnrestricted != jUnrestricted {
			return iUnrestricted
		}
		return keys[i].CreateTime.AsTime().Before(keys[j].CreateTime.AsTime())
	})
}

func printKeyTable(w io.Writer, projectID string, summaries []APIKeySummary) error {
	ew := &errWriter{w: w}
	if len(summaries) == 0 {
		ew.println("No API keys found in this project.")
		return ew.err
	}

	ew.println(StyleAccent.Render(fmt.Sprintf("Fetching API Keys for project: %s\n", projectID)))

	// Pad raw strings BEFORE applying lipgloss styling so ANSI codes do not break alignment.
	h1 := StyleAccent.Render(fmt.Sprintf("%-35s", "Display Name"))
	h2 := StyleAccent.Render(fmt.Sprintf("%-12s", "Created"))
	h3 := StyleAccent.Render(fmt.Sprintf("%-30s", "API Restrictions"))
	h4 := StyleAccent.Render("API Key")

	ew.printf("%s | %s | %s | %s\n", h1, h2, h3, h4)
	ew.println(StyleCommand.Render(strings.Repeat("-", 105)))

	for _, s := range summaries {
		dispName := truncateDisplay(s.DisplayName, 33)
		createdFormatted := s.CreateTime
		if len(createdFormatted) >= 10 {
			createdFormatted = createdFormatted[:10]
		}

		paddedName := fmt.Sprintf("%-35s", dispName)
		paddedDate := fmt.Sprintf("%-12s", createdFormatted)
		paddedRest := fmt.Sprintf("%-30s", s.RestrictionsText)
		paddedKey := fmt.Sprintf("%-15s", s.KeyTruncated)

		coloredDate := StyleMuted.Render(paddedDate)
		coloredKey := StyleMuted.Render(paddedKey)
		coloredRest := styleRestriction(s, paddedRest)

		ew.printf("%s | %s | %s | %s\n", paddedName, coloredDate, coloredRest, coloredKey)
	}

	ew.printf("\nTotal API keys found: %d\n", len(summaries))
	return ew.err
}

func styleRestriction(s APIKeySummary, padded string) string {
	switch {
	case !s.IsUnrestricted:
		return StylePass.Render(padded)
	case s.RestrictionsText == "Unrestricted (ALL APIs)*":
		return StyleWarn.Render(padded)
	default:
		return StyleFail.Render(padded)
	}
}

func isUnrestrictedAPI(k *apikeyspb.Key) bool {
	return k.Restrictions == nil || len(k.Restrictions.ApiTargets) == 0
}

func restrictionsText(k *apikeyspb.Key) string {
	if k.Restrictions == nil {
		return "Unrestricted (ALL APIs)"
	}
	apiTargets := k.Restrictions.ApiTargets
	if len(apiTargets) == 0 {
		return "Unrestricted (ALL APIs)*"
	}
	if len(apiTargets) == 1 {
		return truncateDisplay(apiTargets[0].Service, 28)
	}
	return fmt.Sprintf("Restricted (%d APIs)", len(apiTargets))
}
