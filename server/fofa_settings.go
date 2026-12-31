package server

import (
	"errors"
	"strings"
)

var errFOFACredentialsIncomplete = errors.New("fofa_email and fofa_api_key must be saved or cleared together")

// validateFofaCredentialUpdate checks the pair that would result from merging
// an update into the saved credentials. Omitting both fields is always valid
// (no change). A non-empty email or API key requires the other half to be
// present, so saved settings never contain half a credential.
func validateFofaCredentialUpdate(currentEmail, currentKey string, email, key *string) error {
	if email == nil && key == nil {
		return nil
	}
	nextEmail, nextKey := strings.TrimSpace(currentEmail), strings.TrimSpace(currentKey)
	if email != nil {
		nextEmail = strings.TrimSpace(*email)
	}
	if key != nil {
		nextKey = strings.TrimSpace(*key)
	}
	if (nextEmail == "") != (nextKey == "") {
		return errFOFACredentialsIncomplete
	}
	return nil
}
