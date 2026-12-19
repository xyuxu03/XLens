package model

// AllowedScanActions returns the actions a caller may attempt for the current
// status. readOnly (viewer) callers get only the non-mutating actions. This is
// a UI hint only: every write endpoint re-validates the transition and role.
func AllowedScanActions(status ScanStatus, readOnly bool) []string {
	read := []string{"view", "report", "results", "diff", "events"}
	if readOnly {
		return read
	}
	switch status {
	case ScanPending:
		return append(read, "cancel")
	case ScanRunning:
		return append(read, "pause", "cancel")
	case ScanPausing:
		return append(read, "cancel")
	case ScanPaused:
		return append(read, "resume", "cancel")
	case ScanCancelling:
		return read
	case ScanFailed:
		return append(read, "retry", "restart", "delete")
	case ScanCompleted, ScanCancelled:
		return append(read, "restart", "delete")
	default:
		// Unknown status: a safe read-only view; never guess a mutation.
		return read
	}
}
