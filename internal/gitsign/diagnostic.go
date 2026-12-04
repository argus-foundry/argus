package gitsign

// FailureStep is a fixed diagnostic code for a helper-side failure. A caller
// can report the step to the daemon without forwarding paths or raw errors.
type FailureStep string

const (
	FailureArgs       FailureStep = "sign arguments"
	FailurePublicKey  FailureStep = "public key"
	FailureRead       FailureStep = "read data file"
	FailureDiscovery  FailureStep = "daemon discovery"
	FailureAuthSetup  FailureStep = "REST auth credential"
	FailureConnection FailureStep = "REST connection"
	FailureTimeout    FailureStep = "sign request timeout"
	FailureRequest    FailureStep = "sign request"
	FailureResponse   FailureStep = "sign response"
	FailureVerify     FailureStep = "verify signature"
	FailureMismatch   FailureStep = "verify public-key mismatch"
	FailureWrite      FailureStep = "write signature"
)

func (s FailureStep) Valid() bool {
	switch s {
	case FailureArgs, FailurePublicKey, FailureRead, FailureDiscovery, FailureAuthSetup,
		FailureConnection, FailureTimeout, FailureRequest, FailureResponse, FailureVerify,
		FailureMismatch, FailureWrite:
		return true
	default:
		return false
	}
}

// FailureReason summarizes a local error without sending filesystem paths,
// arbitrary errors or data from a signature to the daemon.
type FailureReason string

const (
	ReasonMissing    FailureReason = "required input not found"
	ReasonPermission FailureReason = "permission denied"
	ReasonTimedOut   FailureReason = "deadline exceeded"
	ReasonInvalid    FailureReason = "input or response is invalid"
	ReasonUnverified FailureReason = "signature could not be verified"
	ReasonNoKey      FailureReason = "public key is unavailable or invalid"
	ReasonIO         FailureReason = "I/O operation failed"
)

func (r FailureReason) Valid() bool {
	switch r {
	case ReasonMissing, ReasonPermission, ReasonTimedOut, ReasonInvalid, ReasonUnverified, ReasonNoKey, ReasonIO:
		return true
	default:
		return false
	}
}
