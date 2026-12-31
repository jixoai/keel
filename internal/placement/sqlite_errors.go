package placement

import (
	"errors"

	"github.com/jixoai/keel/internal/store/storage"
)

// errPromotionContention reports that a promotion pass found the tenant over
// quota after its guarded writes: a concurrent kernel wake committed an active
// row during the pass. The transaction is rolled back and inTx retries, so the
// retry sees the wake's row and stops at the quota instead of committing an
// oversell.
var errPromotionContention = errors.New("placement: promotion lost the tenant quota race")

// isTransientTx reports a retryable transaction failure.
func isTransientTx(err error) bool {
	if errors.Is(err, errPromotionContention) {
		return true
	}
	// The adapter normalizes serialization failure, deadlock and lock timeout
	// (40001/40P01/55P03) to storage.ErrTransient; placement never inspects
	// driver codes.
	return errors.Is(err, storage.ErrTransient)
}
