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
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"cloud.google.com/go/apikeys/apiv2/apikeyspb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestTruncateKey(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "standard_gcp_key", input: "AIzaSyD1234567890abcdef12345xZ19A", want: "AIzaSy...xZ19A"},
		{name: "boundary_13_chars", input: "1234567890123", want: "123456...90123"},
		{name: "boundary_12_chars", input: "123456789012", want: "123456789012"},
		{name: "short_key", input: "short", want: "short"},
		{name: "empty_key", input: "", want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := truncateKey(tc.input); got != tc.want {
				t.Errorf("truncateKey(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestTruncateDisplay(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		maxRunes int
		want     string
	}{
		{name: "fits_within_limit", input: "Maps Key", maxRunes: 33, want: "Maps Key"},
		{name: "ascii_truncated", input: "Very Long Production Server API Key Name", maxRunes: 20, want: "Very Long Product..."},
		{name: "multibyte_utf8_safe", input: "日本語のAPIキー管理テスト文字列", maxRunes: 10, want: "日本語のAPI..."},
		{name: "exact_limit", input: "1234567890", maxRunes: 10, want: "1234567890"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := truncateDisplay(tc.input, tc.maxRunes); got != tc.want {
				t.Errorf("truncateDisplay(%q, %d) = %q, want %q", tc.input, tc.maxRunes, got, tc.want)
			}
		})
	}
}

func TestIsUnrestrictedAPIAndRestrictionsText(t *testing.T) {
	tests := []struct {
		name             string
		key              *apikeyspb.Key
		wantUnrestricted bool
		wantText         string
	}{
		{
			name:             "nil_restrictions",
			key:              &apikeyspb.Key{},
			wantUnrestricted: true,
			wantText:         "Unrestricted (ALL APIs)",
		},
		{
			name: "app_restricted_no_api_targets",
			key: &apikeyspb.Key{
				Restrictions: &apikeyspb.Restrictions{
					ClientRestrictions: &apikeyspb.Restrictions_ServerKeyRestrictions{
						ServerKeyRestrictions: &apikeyspb.ServerKeyRestrictions{AllowedIps: []string{"10.0.0.1"}},
					},
				},
			},
			wantUnrestricted: true,
			wantText:         "Unrestricted (ALL APIs)*",
		},
		{
			name: "single_short_api_target",
			key: &apikeyspb.Key{
				Restrictions: &apikeyspb.Restrictions{
					ApiTargets: []*apikeyspb.ApiTarget{{Service: "maps-backend.googleapis.com"}},
				},
			},
			wantUnrestricted: false,
			wantText:         "maps-backend.googleapis.com",
		},
		{
			name: "single_long_api_target",
			key: &apikeyspb.Key{
				Restrictions: &apikeyspb.Restrictions{
					ApiTargets: []*apikeyspb.ApiTarget{{Service: "generativelanguage-very-long.googleapis.com"}},
				},
			},
			wantUnrestricted: false,
			wantText:         "generativelanguage-very-l...",
		},
		{
			name: "multiple_api_targets",
			key: &apikeyspb.Key{
				Restrictions: &apikeyspb.Restrictions{
					ApiTargets: []*apikeyspb.ApiTarget{
						{Service: "compute.googleapis.com"},
						{Service: "storage.googleapis.com"},
					},
				},
			},
			wantUnrestricted: false,
			wantText:         "Restricted (2 APIs)",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isUnrestrictedAPI(tc.key); got != tc.wantUnrestricted {
				t.Errorf("isUnrestrictedAPI(%v) = %t, want %t", tc.key.Restrictions, got, tc.wantUnrestricted)
			}
			if got := restrictionsText(tc.key); got != tc.wantText {
				t.Errorf("restrictionsText(%v) = %q, want %q", tc.key.Restrictions, got, tc.wantText)
			}
		})
	}
}

func TestSortKeys(t *testing.T) {
	t1 := time.Date(2025, 1, 10, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 2, 10, 0, 0, 0, 0, time.UTC)

	restrictedOld := &apikeyspb.Key{
		DisplayName: "restricted-old",
		CreateTime:  timestamppb.New(t1),
		Restrictions: &apikeyspb.Restrictions{
			ApiTargets: []*apikeyspb.ApiTarget{{Service: "storage.googleapis.com"}},
		},
	}
	unrestrictedNew := &apikeyspb.Key{
		DisplayName: "unrestricted-new",
		CreateTime:  timestamppb.New(t2),
	}
	unrestrictedOld := &apikeyspb.Key{
		DisplayName: "unrestricted-old",
		CreateTime:  timestamppb.New(t1),
	}

	keys := []*apikeyspb.Key{restrictedOld, unrestrictedNew, unrestrictedOld}
	inputOrder := []string{"restricted-old", "unrestricted-new", "unrestricted-old"}
	sortKeys(keys)

	wantOrder := []string{"unrestricted-old", "unrestricted-new", "restricted-old"}
	for i, want := range wantOrder {
		if got := keys[i].DisplayName; got != want {
			t.Errorf("sortKeys(%v)[%d].DisplayName = %q, want %q", inputOrder, i, got, want)
		}
	}
}

func TestFormatAPIError(t *testing.T) {
	tests := []struct {
		name        string
		inputErr    error
		projectID   string
		wantNil     bool
		wantContain string
	}{
		{
			name:      "nil_error",
			inputErr:  nil,
			projectID: "demo-project",
			wantNil:   true,
		},
		{
			name:        "service_disabled",
			inputErr:    errors.New("rpc error: code = PermissionDenied desc = SERVICE_DISABLED"),
			projectID:   "demo-project",
			wantContain: "gcloud services enable apikeys.googleapis.com --project=demo-project",
		},
		{
			name:        "permission_denied",
			inputErr:    errors.New("rpc error: code = PermissionDenied desc = denied"),
			projectID:   "demo-project",
			wantContain: "roles/serviceusage.apiKeysViewer",
		},
		{
			name:        "other_error_passthrough",
			inputErr:    errors.New("deadline exceeded"),
			projectID:   "demo-project",
			wantContain: "deadline exceeded",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := formatAPIError(tc.inputErr, tc.projectID)
			if tc.wantNil {
				if got != nil {
					t.Errorf("formatAPIError(%v, %q) = %v, want nil", tc.inputErr, tc.projectID, got)
				}
				return
			}
			if got == nil || !strings.Contains(got.Error(), tc.wantContain) {
				t.Errorf("formatAPIError(%v, %q) = %v, want substring %q", tc.inputErr, tc.projectID, got, tc.wantContain)
			}
		})
	}
}

func TestExtractQuotaProjectID(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "valid_quota_project", raw: `{"type":"authorized_user","quota_project_id":"my-quota-proj"}`, want: "my-quota-proj"},
		{name: "trimmed_whitespace", raw: `{"quota_project_id":"  spaced-proj  "}`, want: "spaced-proj"},
		{name: "missing_field", raw: `{"type":"service_account"}`, want: ""},
		{name: "invalid_json", raw: `{not-json`, want: ""},
		{name: "empty_bytes", raw: "", want: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractQuotaProjectID([]byte(tc.raw)); got != tc.want {
				t.Errorf("extractQuotaProjectID(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestResolveProjectID_Precedence(t *testing.T) {
	origFlag := projectFlag
	t.Cleanup(func() { projectFlag = origFlag })

	t.Run("flag_overrides_env", func(t *testing.T) {
		t.Setenv("GOOGLE_CLOUD_PROJECT", "env-project")
		projectFlag = "flag-project"
		got, err := resolveProjectID(t.Context())
		if err != nil {
			t.Fatalf("resolveProjectID(flag=%q, env=%q) returned error: %v", projectFlag, "env-project", err)
		}
		if got != "flag-project" {
			t.Errorf("resolveProjectID(flag=%q, env=%q) = %q, want %q", projectFlag, "env-project", got, "flag-project")
		}
	})

	t.Run("env_used_when_flag_empty", func(t *testing.T) {
		t.Setenv("GOOGLE_CLOUD_PROJECT", "env-project")
		projectFlag = ""
		got, err := resolveProjectID(t.Context())
		if err != nil {
			t.Fatalf("resolveProjectID(flag=%q, env=%q) returned error: %v", projectFlag, "env-project", err)
		}
		if got != "env-project" {
			t.Errorf("resolveProjectID(flag=%q, env=%q) = %q, want %q", projectFlag, "env-project", got, "env-project")
		}
	})
}

func TestWriteJSON_EmptySliceEncodesArray(t *testing.T) {
	var buf bytes.Buffer
	empty := make([]APIKeySummary, 0)
	if err := writeJSON(&buf, empty); err != nil {
		t.Fatalf("writeJSON(emptySlice) returned error: %v", err)
	}
	if got := strings.TrimSpace(buf.String()); got != "[]" {
		t.Errorf("writeJSON(emptySlice) = %q, want %q", got, "[]")
	}
}

func TestBuildAPIKeyDetail_JSONContract(t *testing.T) {
	created := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	key := &apikeyspb.Key{
		Name:        "projects/demo/locations/global/keys/k1",
		DisplayName: "Server Key",
		Uid:         "uid-123",
		CreateTime:  timestamppb.New(created),
		Restrictions: &apikeyspb.Restrictions{
			ApiTargets: []*apikeyspb.ApiTarget{{Service: "storage.googleapis.com"}},
			ClientRestrictions: &apikeyspb.Restrictions_ServerKeyRestrictions{
				ServerKeyRestrictions: &apikeyspb.ServerKeyRestrictions{AllowedIps: []string{"192.0.2.1"}},
			},
		},
	}

	detail := buildAPIKeyDetail(key, "AIzaSy...12345")
	if detail.IsUnrestricted {
		t.Errorf("buildAPIKeyDetail(%q).IsUnrestricted = true, want false", key.Name)
	}

	var buf bytes.Buffer
	if err := writeJSON(&buf, detail); err != nil {
		t.Fatalf("writeJSON(detail) returned error: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("json.Unmarshal(%q) returned error: %v", buf.String(), err)
	}
	if got := decoded["uid"]; got != "uid-123" {
		t.Errorf("buildAPIKeyDetail(%q) JSON uid = %v, want %q", key.Name, got, "uid-123")
	}
	if _, ok := decoded["serverIps"]; !ok {
		t.Errorf("buildAPIKeyDetail(%q) JSON missing key %q in %v", key.Name, "serverIps", decoded)
	}
}

func TestPrintKeyTable_Empty(t *testing.T) {
	var buf bytes.Buffer
	if err := printKeyTable(&buf, "demo-project", nil); err != nil {
		t.Fatalf("printKeyTable(%q, nil) returned error: %v", "demo-project", err)
	}
	if !strings.Contains(buf.String(), "No API keys found") {
		t.Errorf("printKeyTable(%q, nil) = %q, want substring %q", "demo-project", buf.String(), "No API keys found")
	}
}

func TestCobraCommands_RegistrationAndArgs(t *testing.T) {
	for _, sub := range []string{"list", "details"} {
		found, _, err := rootCmd.Find([]string{sub})
		if err != nil || found == nil || found.Name() != sub {
			t.Errorf("rootCmd.Find(%q) = (%v, %v), want command %q", sub, found, err, sub)
		}
	}

	if err := detailsCmd.Args(detailsCmd, []string{}); err == nil {
		t.Errorf("detailsCmd.Args([]) = nil, want error for missing key argument")
	}
	if err := detailsCmd.Args(detailsCmd, []string{"key-1"}); err != nil {
		t.Errorf("detailsCmd.Args([%q]) = %v, want nil", "key-1", err)
	}
}
