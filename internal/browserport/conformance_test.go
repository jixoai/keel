package browserport_test

import (
	"testing"

	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/browserport/browserporttest"
)

// TestMockConformance runs the exported suite against the in-process mock. Any
// adapter bound in production must pass the same suite.
func TestMockConformance(t *testing.T) {
	browserporttest.Run(t, browserporttest.FactoryFunc(func(t *testing.T) (browserport.Port, browserport.ConformanceFixture) {
		mock := browserport.NewMock(browserport.DefaultMockConfig())
		return mock, mock.Fixture()
	}))
}

// TestMockFixtureCoversEveryRole keeps the fixture and the suite in lockstep:
// a suite role without a page would fail at run time, so the fixture test
// fails first and names the missing role.
func TestMockFixtureCoversEveryRole(t *testing.T) {
	mock := browserport.NewMock(browserport.DefaultMockConfig())
	roles := mock.Fixture().Roles
	for _, role := range []string{
		browserport.FixtureOpen, browserport.FixtureHuman, browserport.FixtureForm,
		browserport.FixtureDownload, browserport.FixtureUnknown,
		browserport.FixtureCredential, browserport.FixtureLarge, browserport.FixtureTimeout,
	} {
		if roles[role] == "" {
			t.Fatalf("mock fixture has no page for role %q", role)
		}
	}
}
