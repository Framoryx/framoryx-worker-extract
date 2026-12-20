package coordination

// ExecutionKind identifies the coordination state reported by the service.
type ExecutionKind string

// ExecutionUnassigned reports no active attempt and no accepted result; it does not imply eligibility.
const ExecutionUnassigned ExecutionKind = "unassigned"

// ExecutionActive reports a current attempt held by its acquirer.
const ExecutionActive ExecutionKind = "active"

// ExecutionCompleted reports a durably accepted result.
const ExecutionCompleted ExecutionKind = "completed"

// ExecutionFailed reports a durably recorded terminal failure.
const ExecutionFailed ExecutionKind = "failed"
