package criminal

import (
	"openxcms/internal/domain/standing"
	"openxcms/internal/engine"
)

// releaseUseCases are warrants (CR-30 to CR-32) and bonds (CR-21, CR-26) for
// one defendant. Notices to law enforcement, forfeiture, and the money of a
// bond are not modeled yet.
func releaseUseCases() []engine.UseCase {
	defendant := []string{"defendant"}
	return []engine.UseCase{
		standing.Begin{UseCase: "criminal.IssueWarrant", Kind: standing.Warrant, Roles: defendant},
		standing.End{UseCase: "criminal.EndWarrant", Kind: standing.Warrant, Reasons: []string{"served", "recalled", "quashed"}},
		standing.Begin{UseCase: "criminal.PostBond", Kind: standing.Bond, Roles: defendant, Amount: true},
		standing.End{UseCase: "criminal.EndBond", Kind: standing.Bond, Reasons: []string{"exonerated", "forfeited", "revoked"}},
	}
}
