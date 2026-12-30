package ingestion

import "errors"

// ErrFeatureDisabled is what Sync returns while the ingestion feature flag is
// off. It is not a failure: the service was reached and answered, it simply
// declines to do the work. The handler turns it into a deliberately harmless
// response rather than an error, so a caller can confirm the deployment is
// alive without the feature itself being reachable.
var ErrFeatureDisabled = errors.New("email ingestion is disabled")
