// Package differentialfixture defines shared differential manifest fields.
package differentialfixture

import (
	"fmt"
	"slices"
)

// CrosswalkPair is reviewed evidence that an engine diagnostic represents
// the same finding as a PHPStan identifier in a differential fixture.
type CrosswalkPair struct {
	EngineCode        string `json:"engineCode"`
	PHPStanIdentifier string `json:"phpstanIdentifier"`
}

// ValidateCrosswalkPairs rejects mappings not backed by both of the case's
// expectation lists.
func ValidateCrosswalkPairs(pairs []CrosswalkPair, engineCodes, phpstanIdentifiers []string) error {
	for _, pair := range pairs {
		if pair.EngineCode == "" || !slices.Contains(engineCodes, pair.EngineCode) {
			return fmt.Errorf("crosswalk pair names unexpected engine code %q", pair.EngineCode)
		}
		if pair.PHPStanIdentifier == "" || !slices.Contains(phpstanIdentifiers, pair.PHPStanIdentifier) {
			return fmt.Errorf("crosswalk pair names unexpected PHPStan identifier %q", pair.PHPStanIdentifier)
		}
	}
	return nil
}
