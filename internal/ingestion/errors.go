package ingestion

import "errors"

// ErrFeatureDisabled is what Sync returns while the ingestion feature flag is
// off. It is not a failure: the service was reached and answered, it simply
// declines to do the work. The handler turns it into a deliberately harmless
// response rather than an error, so a caller can confirm the deployment is
// alive without the feature itself being reachable.
var ErrFeatureDisabled = errors.New("email ingestion is disabled")

// ErrNoSenderConfigured is returned when a run is attempted with no accepted
// senders. It is a refusal rather than a default: the sender filter is matched
// as a substring, so an empty list would match every message in the mailbox and
// a misconfigured run would ingest unrelated mail instead of doing nothing.
var ErrNoSenderConfigured = errors.New("no ingestion sender configured")
