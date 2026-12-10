package coordination

// ProblemCode is the stable code carried by a coordination problem response.
type ProblemCode string

// CodeInvalidRequest reports an invalid representation or domain rule.
const CodeInvalidRequest ProblemCode = "invalid_request"

// CodeUnauthenticated reports a missing or invalid caller identity.
const CodeUnauthenticated ProblemCode = "unauthenticated"

// CodeForbidden reports an operation not authorized for the caller.
const CodeForbidden ProblemCode = "forbidden"

// CodeJobNotFound reports a job unknown to the service.
const CodeJobNotFound ProblemCode = "job_not_found"

// CodeJobNotEligible reports a job that cannot be acquired.
const CodeJobNotEligible ProblemCode = "job_not_eligible"

// CodeAttemptUnavailable reports that another acquisition holds the job.
const CodeAttemptUnavailable ProblemCode = "attempt_unavailable"

// CodeAttemptObsolete reports an expired, closed or superseded attempt.
const CodeAttemptObsolete ProblemCode = "attempt_obsolete"

// CodeResultConflict reports a result different from the one already accepted.
const CodeResultConflict ProblemCode = "result_conflict"

// CodeFailureConflict reports a failure different from the one already recorded.
const CodeFailureConflict ProblemCode = "failure_conflict"

// CodeCoordinationUnavailable reports a temporarily unavailable service.
const CodeCoordinationUnavailable ProblemCode = "coordination_unavailable"

// CodeInternalError reports an internal service error.
const CodeInternalError ProblemCode = "internal_error"

func (c ProblemCode) known() bool {
	switch c {
	case CodeInvalidRequest, CodeUnauthenticated, CodeForbidden, CodeJobNotFound, CodeJobNotEligible,
		CodeAttemptUnavailable, CodeAttemptObsolete, CodeResultConflict, CodeFailureConflict,
		CodeCoordinationUnavailable, CodeInternalError:
		return true
	default:
		return false
	}
}
