// The protected service. It answers every request with a description of what it received,
// so a scenario can tell whether a request got through the limiter.
package main

import (
	"net/http"
	"os"

	"sdlab/platform/lib"
)

var (
	hostname, _ = os.Hostname()
	instance    = lib.Str("INSTANCE", hostname)
)

func main() {
	lib.Serve(lib.Int("PORT", 3100), "upstream", func(w http.ResponseWriter, r *http.Request) error {
		if r.URL.Path == "/healthz" {
			lib.JSON(w, 200, map[string]string{"status": "ok"})
			return nil
		}
		lib.JSON(w, 200, map[string]any{
			"service": "upstream", "instance": instance,
			"method": r.Method, "path": r.URL.Path, "query": r.URL.RawQuery,
		})
		return nil
	})
}
