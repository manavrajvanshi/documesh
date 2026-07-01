package documents

import httputil "github.com/zamp/document-processor/internal/platform/http"

func init() {
	httputil.RegisterNotFoundMapper(ErrNotFound)
}
