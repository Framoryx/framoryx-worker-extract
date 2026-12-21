package processing

import "time"

// Config defines explicit processing, lease and reconciliation budgets.
type Config struct {
	ProcessingTimeout     time.Duration
	RenewInterval         time.Duration
	LeaseSafetyMargin     time.Duration
	ReconciliationTimeout time.Duration
	RetryInterval         time.Duration
}
