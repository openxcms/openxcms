package accounts

import "testing"

// A refusal is an answer to the user, not a failure to retry.
func TestRejectIsNotAnError(t *testing.T) {
	const why = "The user name “Zoë” is already in use."
	if v, msg, err := reject(why); v != nil || msg != why || err != nil {
		t.Errorf("%v, %q, %v", v, msg, err)
	}
}
