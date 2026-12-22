package chat

import (
	"context"
	"time"

	"dbusvn/router/internal/db"
	"dbusvn/router/internal/handlerutil"
)

// spamCaptureFromContext builds the per-request spam row (issue #2661) from
// the attribution the capture middleware stamped, masked key included. A nil
// return means the request never passed the middleware — internal callers,
// fixtures — and the recorder writes nothing rather than a row with a guessed
// address.
func spamCaptureFromContext(ctx context.Context, maskedKey, status string, statusCode int) *db.SpamRequestInsert {
	meta := handlerutil.ClientMetaFromContext(ctx)
	if meta.IP == "" {
		return nil
	}
	return &db.SpamRequestInsert{
		Ts:         time.Now().UTC().UnixMicro(),
		ClientIP:   meta.IP,
		Country:    meta.Country,
		MaskedKey:  maskedKey,
		Status:     status,
		StatusCode: statusCode,
	}
}
