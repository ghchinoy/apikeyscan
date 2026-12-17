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
	"errors"
	"fmt"
	"io"
	"strings"

	apikeys "cloud.google.com/go/apikeys/apiv2"
	"cloud.google.com/go/apikeys/apiv2/apikeyspb"
	"github.com/spf13/cobra"
	"google.golang.org/api/iterator"
)

var showFullKey bool

// APIKeyDetail represents the full configuration and restrictions of a single API key.
type APIKeyDetail struct {
	Name             string   `json:"name"`
	DisplayName      string   `json:"displayName"`
	UID              string   `json:"uid"`
	KeyString        string   `json:"keyString"`
	CreateTime       string   `json:"createTime"`
	UpdateTime       string   `json:"updateTime,omitempty"`
	IsUnrestricted   bool     `json:"isUnrestricted"`
	APITargets       []string `json:"apiTargets,omitempty"`
	BrowserReferrers []string `json:"browserReferrers,omitempty"`
	ServerIPs        []string `json:"serverIps,omitempty"`
	AndroidApps      []string `json:"androidApps,omitempty"`
	IOSBundles       []string `json:"iosBundles,omitempty"`
}

var detailsCmd = &cobra.Command{
	Use:     "details [KEY_ID_OR_NAME]",
	GroupID: auditGroupID,
	Short:   "Get details for a specific API key",
	Long: `Provides a deep-dive view into a specific API key's configuration.
It displays all assigned application restrictions (IPs, HTTP Referrers, iOS/Android apps)
as well as explicit API targets.

By default, the API key string itself is truncated to prevent accidental exposure
(e.g., in screenshots or CI/CD logs). Use the --full flag to display the entire key.

If the key is unrestricted, it will prominently warn the user.`,
	Example: `  # Get details with a safely truncated key string
  apikeyscan details my-api-key

  # Expose the full, unmasked API key string
  apikeyscan details my-api-key --full

  # Output full details as JSON (key will be truncated unless --full is passed)
  apikeyscan details my-api-key --json`,
	Args: cobra.ExactArgs(1),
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

		keyArg := args[0]

		// 1. Try fetching directly by full resource name or key ID.
		nameToFetch := keyArg
		if !strings.HasPrefix(nameToFetch, "projects/") {
			nameToFetch = fmt.Sprintf("projects/%s/locations/global/keys/%s", projectID, nameToFetch)
		}

		targetKey, err := client.GetKey(ctx, &apikeyspb.GetKeyRequest{Name: nameToFetch})

		// 2. Fallback to searching by Display Name or UID.
		if err != nil {
			parent := fmt.Sprintf("projects/%s/locations/global", projectID)
			it := client.ListKeys(ctx, &apikeyspb.ListKeysRequest{Parent: parent})
			found := false

			for {
				k, errList := it.Next()
				if errors.Is(errList, iterator.Done) {
					break
				}
				if errList != nil {
					return formatAPIError(errList, projectID)
				}

				if k.DisplayName == keyArg || k.Uid == keyArg {
					targetKey = k
					found = true
					break
				}
			}

			if !found {
				return fmt.Errorf("could not find an API key matching ID, UID, or Display Name %q", keyArg)
			}
		}

		// 3. Fetch the key string value.
		finalKeyString := "ERROR (could not fetch)"
		resp, err := client.GetKeyString(ctx, &apikeyspb.GetKeyStringRequest{Name: targetKey.Name})
		if err == nil {
			finalKeyString = resp.KeyString
			if !showFullKey {
				finalKeyString = truncateKey(resp.KeyString)
			}
		}

		// 4. Build detail struct.
		detail := buildAPIKeyDetail(targetKey, finalKeyString)

		if jsonOutput {
			return writeJSON(cmd.OutOrStdout(), detail)
		}

		// 5. Render standard CLI output.
		return printKeyDetails(cmd.OutOrStdout(), targetKey, detail)
	},
}

func init() {
	detailsCmd.Flags().BoolVar(&showFullKey, "full", false, "Show the full API key string instead of truncating it")
	rootCmd.AddCommand(detailsCmd)
}

func buildAPIKeyDetail(targetKey *apikeyspb.Key, keyString string) APIKeyDetail {
	detail := APIKeyDetail{
		Name:           targetKey.Name,
		DisplayName:    targetKey.DisplayName,
		UID:            targetKey.Uid,
		KeyString:      keyString,
		CreateTime:     targetKey.CreateTime.AsTime().String(),
		IsUnrestricted: isUnrestrictedAPI(targetKey),
	}
	if targetKey.UpdateTime != nil {
		detail.UpdateTime = targetKey.UpdateTime.AsTime().String()
	}

	if targetKey.Restrictions == nil {
		return detail
	}

	for _, t := range targetKey.Restrictions.ApiTargets {
		detail.APITargets = append(detail.APITargets, t.Service)
	}

	switch {
	case targetKey.Restrictions.GetBrowserKeyRestrictions() != nil:
		detail.BrowserReferrers = targetKey.Restrictions.GetBrowserKeyRestrictions().AllowedReferrers
	case targetKey.Restrictions.GetServerKeyRestrictions() != nil:
		detail.ServerIPs = targetKey.Restrictions.GetServerKeyRestrictions().AllowedIps
	case targetKey.Restrictions.GetAndroidKeyRestrictions() != nil:
		for _, app := range targetKey.Restrictions.GetAndroidKeyRestrictions().AllowedApplications {
			detail.AndroidApps = append(detail.AndroidApps, fmt.Sprintf("%s (%s)", app.PackageName, app.Sha1Fingerprint))
		}
	case targetKey.Restrictions.GetIosKeyRestrictions() != nil:
		detail.IOSBundles = targetKey.Restrictions.GetIosKeyRestrictions().AllowedBundleIds
	}

	return detail
}

func printKeyDetails(w io.Writer, targetKey *apikeyspb.Key, detail APIKeyDetail) error {
	ew := &errWriter{w: w}
	ew.println(StyleAccent.Render("=== API Key Details ==="))
	ew.printf("Name:         %s\n", StyleMuted.Render(detail.Name))
	ew.printf("Display Name: %s\n", detail.DisplayName)
	ew.printf("UID:          %s\n", StyleID.Render(detail.UID))
	ew.printf("Key String:   %s\n", StyleMuted.Render(detail.KeyString))
	ew.printf("Created:      %s\n", StyleMuted.Render(detail.CreateTime))
	if detail.UpdateTime != "" {
		ew.printf("Updated:      %s\n", StyleMuted.Render(detail.UpdateTime))
	}

	printRestrictions(ew, targetKey, detail)

	if detail.IsUnrestricted {
		ew.println(StyleFail.Render("\nThis API key is unrestricted. To prevent unauthorized use and quota theft, restrict your key to limit how it can be used."))
	}
	return ew.err
}

func printRestrictions(ew *errWriter, targetKey *apikeyspb.Key, detail APIKeyDetail) {
	ew.println(StyleAccent.Render("\n--- Restrictions ---"))
	if targetKey.Restrictions == nil {
		ew.println(StyleFail.Render("Status: FULLY UNRESTRICTED (Dangerous!)"))
		ew.println(StyleMuted.Render("- This key can call any API enabled in the project."))
		ew.println(StyleMuted.Render("- This key can be used from any IP address or application."))
		return
	}

	printAPIRestrictions(ew, targetKey.Restrictions.ApiTargets)
	printAppRestrictions(ew, detail)
}

func printAPIRestrictions(ew *errWriter, targets []*apikeyspb.ApiTarget) {
	if len(targets) == 0 {
		ew.println("API Restrictions:", StyleWarn.Render("Unrestricted (Can call ANY enabled API)"))
		return
	}

	ew.printf("API Restrictions: Restricted to %d API(s):\n", len(targets))
	for _, target := range targets {
		ew.printf("  - %s\n", StyleCommand.Render(target.Service))
		if len(target.Methods) > 0 {
			ew.printf("    Methods: %s\n", StyleMuted.Render(strings.Join(target.Methods, ", ")))
		}
	}
}

func printAppRestrictions(ew *errWriter, detail APIKeyDetail) {
	ew.print("App Restrictions: ")
	switch {
	case len(detail.BrowserReferrers) > 0:
		ew.println("Browser (HTTP Referrers)")
		for _, r := range detail.BrowserReferrers {
			ew.printf("  - %s\n", StyleMuted.Render(r))
		}
	case len(detail.ServerIPs) > 0:
		ew.println("Server (IP Addresses)")
		for _, ip := range detail.ServerIPs {
			ew.printf("  - %s\n", StyleMuted.Render(ip))
		}
	case len(detail.AndroidApps) > 0:
		ew.println("Android Apps")
		for _, app := range detail.AndroidApps {
			ew.printf("  - %s\n", StyleMuted.Render(app))
		}
	case len(detail.IOSBundles) > 0:
		ew.println("iOS Apps")
		for _, bundle := range detail.IOSBundles {
			ew.printf("  - %s\n", StyleMuted.Render(bundle))
		}
	default:
		ew.println(StyleMuted.Render("None (Can be used from anywhere)"))
	}
}
