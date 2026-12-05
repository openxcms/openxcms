package e2e

import (
	"testing"
	"time"
)

// Sign out in the File menu (ADR 0029) ends the session. Against the
// stand-in, the demo then signs the browser into its default user (Rosa
// Okafor); against the real API with OIDC, the workspace is sent to sign
// in again (tests/integration/signin_test.go covers the session's end).
func TestSignOut(t *testing.T) {
	base := site(t, true)
	daniel := browser(t, base, danielID)
	eventually(t, daniel, "signed in as Daniel", `(document.querySelector('.menubar-user')?.getAttribute('aria-label') || '').includes('Daniel Whitfield')`, 5*time.Second)
	if !menuHas(t, daniel, "file", "app.signOut") {
		t.Fatal("the File menu has no Sign out")
	}
	run(t, daniel, clickCommand(`.menu-title[data-menu="file"]`))
	axeScan(t, daniel, "file menu", "#menu-file")
	run(t, daniel, clickCommand(`#menu-file .menu-item[data-command="app.signOut"]`))
	eventually(t, daniel, "signed out", `(document.querySelector('.menubar-user')?.getAttribute('aria-label') || '').includes('Rosa Okafor')`, 5*time.Second)
}
