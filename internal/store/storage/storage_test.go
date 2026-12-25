package storage

import (
	"errors"
	"strings"
	"testing"
)

func TestCapabilitiesRequire(t *testing.T) {
	full := Capabilities{
		Durable:            true,
		Migrations:         true,
		RowLevelSecurity:   true,
		CrossProcessLeases: true,
		ListenNotify:       true,
	}
	if err := full.Require(full); err != nil {
		t.Fatalf("full capabilities rejected: %v", err)
	}
	if err := (Capabilities{}).Require(Capabilities{}); err != nil {
		t.Fatalf("empty requirement rejected: %v", err)
	}

	err := Capabilities{Durable: true}.Require(Capabilities{Durable: true, CrossProcessLeases: true})
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("missing capability error = %v, want ErrUnsupported", err)
	}
	if !strings.Contains(err.Error(), "cross_process_leases") {
		t.Fatalf("missing capability error %q does not name cross_process_leases", err)
	}
	if strings.Contains(err.Error(), "durable") {
		t.Fatalf("error names a satisfied capability: %q", err)
	}
}

func TestCapabilitiesRequireNamesEveryMissingCapability(t *testing.T) {
	err := Capabilities{}.Require(Capabilities{
		Durable:            true,
		RowLevelSecurity:   true,
		CrossProcessLeases: true,
	})
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("error = %v, want ErrUnsupported", err)
	}
	for _, name := range []string{"durable", "row_level_security", "cross_process_leases"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not name %s", err, name)
		}
	}
}

// TestNormalizedErrorsAreDistinct pins the taxonomy: the four sentinels must
// never satisfy each other, because callers branch with errors.Is on exactly
// these values.
func TestNormalizedErrorsAreDistinct(t *testing.T) {
	all := []error{ErrNotFound, ErrConflict, ErrTransient, ErrUnsupported}
	for i, want := range all {
		for j, other := range all {
			if i != j && errors.Is(other, want) {
				t.Errorf("sentinel %d matches sentinel %d", j, i)
			}
		}
	}
}
