package server

import (
	"errors"
	"testing"
)

func fofaStringPtr(value string) *string { return &value }

func TestValidateFofaCredentialUpdate(t *testing.T) {
	cases := []struct {
		name                     string
		currentEmail, currentKey string
		email, key               *string
		wantErr                  bool
	}{
		{name: "unchanged", currentEmail: "only@example.test"},
		{name: "save complete pair", email: fofaStringPtr("analyst@example.test"), key: fofaStringPtr("key")},
		{name: "complete saved pair with new email only", currentEmail: "old@example.test", currentKey: "old-key", email: fofaStringPtr("new@example.test")},
		{name: "complete saved pair with new key only", currentEmail: "old@example.test", currentKey: "old-key", key: fofaStringPtr("new-key")},
		{name: "saved email completed by key", currentEmail: "old@example.test", key: fofaStringPtr("new-key")},
		{name: "clear complete saved pair", currentEmail: "old@example.test", currentKey: "old-key", email: fofaStringPtr(""), key: fofaStringPtr("")},
		{name: "whitespace clears both", currentEmail: "old@example.test", currentKey: "old-key", email: fofaStringPtr("  "), key: fofaStringPtr("\t")},
		{name: "email without key", email: fofaStringPtr("analyst@example.test"), wantErr: true},
		{name: "key without email", key: fofaStringPtr("fofa-key"), wantErr: true},
		{name: "complete pair clearing key only", currentEmail: "old@example.test", currentKey: "old-key", key: fofaStringPtr(""), wantErr: true},
		{name: "key completed with blank email", currentEmail: "old@example.test", currentKey: "old-key", email: fofaStringPtr(""), key: fofaStringPtr("new-key"), wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateFofaCredentialUpdate(tc.currentEmail, tc.currentKey, tc.email, tc.key)
			if tc.wantErr {
				if !errors.Is(err, errFOFACredentialsIncomplete) {
					t.Fatalf("error = %v, want incomplete-credential error", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestFOFAStatusAndCredentials(t *testing.T) {
	t.Setenv("FOFA_EMAIL", "")
	t.Setenv("FOFA_KEY", "")

	saved := &Manager{fofaEmail: " saved@example.test ", fofaKey: " saved-key "}
	if email, key := saved.FOFAStored(); email != "saved@example.test" || key != "saved-key" {
		t.Fatalf("saved credentials = %q / %q", email, key)
	}
	if email, key := saved.FOFACredentials(); email != "saved@example.test" || key != "saved-key" {
		t.Fatalf("effective credentials = %q / %q", email, key)
	}
	if emailSet, keySet, source := saved.FOFAStatus(); !emailSet || !keySet || source != "settings" {
		t.Fatalf("status = %v %v %q, want settings", emailSet, keySet, source)
	}

	partial := &Manager{fofaEmail: "only@example.test"}
	if email, key := partial.FOFACredentials(); email != "" || key != "" {
		t.Fatalf("partial saved pair must not be effective: %q / %q", email, key)
	}

	envOnly := &Manager{}
	t.Setenv("FOFA_EMAIL", "env@example.test")
	t.Setenv("FOFA_KEY", "env-key")
	if email, key := envOnly.FOFACredentials(); email != "" || key != "" {
		t.Fatalf("environment must not be reported as saved credentials: %q / %q", email, key)
	}
	if emailSet, keySet, source := envOnly.FOFAStatus(); emailSet || keySet || source != "environment" {
		t.Fatalf("env status = %v %v %q, want environment", emailSet, keySet, source)
	}

	t.Setenv("FOFA_KEY", "")
	if emailSet, keySet, source := envOnly.FOFAStatus(); emailSet || keySet || source != "none" {
		t.Fatalf("partial env status = %v %v %q, want none", emailSet, keySet, source)
	}
}
