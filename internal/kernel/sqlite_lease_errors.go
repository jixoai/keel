package kernel

import (
	"errors"

	"github.com/jixoai/keel/internal/store/storage"
)

// Claim attempt bounds and sentinels used by the SQLite lease authority
// (sqlite_leases.go). They lived in the removed PostgreSQL kernel file;
// SQLite is the only kernel backend (issue #749).

// claimScanAttempts bounds the re-scan loop of a global claim.
const claimScanAttempts = 4

// errClaimCandidateLost means the candidate stopped being claimable between the
// scan and the guarded write (another writer settled or re-leased it). The
// caller rolls back and re-scans.
var errClaimCandidateLost = errors.New("kernel: claim candidate lost")

// errClaimPlacementBlocked means claim admission moved the pending head into
// the placement queue (or terminalized it as admission-failed). The transaction
// must commit that transition; the caller answers ErrNoRunnable.
var errClaimPlacementBlocked = errors.New("kernel: claim blocked by placement admission")

// isRetryableStorage reports a failure the storage contract classified as safe
// to replay (serialization failure, deadlock, lock unavailable). The adapter
// attaches storage.ErrTransient while keeping the driver error in the chain.
func isRetryableStorage(err error) bool {
	return errors.Is(err, storage.ErrTransient)
}
