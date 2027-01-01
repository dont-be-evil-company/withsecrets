// Package envname validates portable shell environment variable identifiers.
package envname

import (
	"fmt"
	"regexp"
)

var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Validate rejects names that cannot safely be used as shell identifiers.
func Validate(name string) error {
	if !identifier.MatchString(name) {
		return fmt.Errorf("invalid environment variable name %q: expected [A-Za-z_][A-Za-z0-9_]*", name)
	}
	return nil
}
