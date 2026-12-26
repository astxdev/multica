// FORK: wiring of the client records (internal/ext).
package main

import (
	"github.com/multica-ai/multica/server/internal/ext"
	"github.com/multica-ai/multica/server/internal/handler"
)

// clientFileStore hands the server's storage to ext, keeping a missing storage
// as a nil interface.
func clientFileStore(h *handler.Handler) ext.FileStore {
	if h.Storage == nil {
		return nil
	}
	return h.Storage
}
