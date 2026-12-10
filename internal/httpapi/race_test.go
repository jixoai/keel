//go:build race

package httpapi

// raceEnabled reports a -race build, so a wall-clock TTL test can skip itself
// instead of stretching the suite.
const raceEnabled = true
