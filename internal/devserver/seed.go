package devserver

import "time"

// The same groups and messages as migrations/dev-seed (0002 and 0005, which
// gives groups roles). TestDevSeedGroupsMatchServer keeps them in step.

const (
	rosaID   = "7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11"
	danielID = "c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22"
)

func seedGroups() []*group {
	return []*group{
		{ID: "3f1a9c2e-5b7d-4e8f-a6c1-0d2e4f6a8b31", Name: "Probate team", Description: "Everyone working probate and guardianship matters", Members: []string{rosaID, danielID}},
		{ID: "8d2b4e6f-1a3c-4b5d-9e7f-2c4a6e8b0d42", Name: "Intake desk", Description: "Clerks who review incoming filings", Members: []string{rosaID}, Roles: []string{"clerk"}},
		// Daniel, an examiner, also coordinates hearings through this group.
		{ID: "6c3e9a1f-2d4b-4f8a-b7c5-1e9d3a5f7b53", Name: "Hearing coordinators", Description: "Staff who set, move, and vacate hearings", Members: []string{danielID}, Roles: []string{"hearing_coordinator"}},
	}
}

func seedMessages() []message {
	at := func(s string) time.Time { t, _ := time.Parse(time.RFC3339, s); return t }
	return []message{
		{ID: "0a1b2c3d-0000-4000-8000-000000000001", From: danielID, ToGroup: "3f1a9c2e-5b7d-4e8f-a6c1-0d2e4f6a8b31",
			Body: "Reminder: accountings for the March calendar are due to examiners by Friday.", Sent: at("2027-03-15T16:05:00-07:00")},
		{ID: "0a1b2c3d-0000-4000-8000-000000000002", From: danielID, ToUser: rosaID,
			Body: "Can you check whether the Byrne inventory came in with the appraisal attachment?", Sent: at("2027-03-16T08:40:00-07:00")},
	}
}
