// Package handlrs holds the small HTTP handlers that belong to no domain, such as the settings and the metrics.
package handlrs

import (
	"fmt"
	"net/http"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Admin handler adds an /metrics endpoint for prometheus
// other observability features can and will be added in the future.
func Admin() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(writer http.ResponseWriter, _ *http.Request) {
		content := `
<a href="/metrics">/metrics</a>
`
		_, _ = fmt.Fprint(writer, content)
	})
	mux.Handle("/metrics", promhttp.Handler())
	return mux
}
