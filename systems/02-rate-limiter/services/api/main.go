// Rate limiter API walking skeleton.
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
	port := lib.Int("PORT", 3000)
	lib.Serve(port, "rate-limiter-api", func(w http.ResponseWriter, r *http.Request) error {
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/health":
			lib.JSON(w, 200, map[string]string{
				"status":   "ok",
				"instance": instance,
			})
			return nil
		default:
			return lib.Fail(404, "Not found")
		}
	})
}
