package urlshortener

import (
	"errors"
	"strconv"

	"sdlab/platform/lib"
)

// Load is the traffic of `lab load`: redirects, with most of them going to two hot links.
var Load = &lib.LoadProfile{
	HitLabel: "cache hit %",
	Setup: func(send func(method, path string, body any) (lib.Reply, error)) ([]lib.LoadRequest, error) {
		var targets []lib.LoadRequest
		for i := range 10 {
			reply, err := send("POST", "/api/links", map[string]any{"url": "https://example.com/load/" + strconv.Itoa(i)})
			if err != nil {
				return nil, err
			}
			if reply.Status == 201 {
				targets = append(targets, lib.LoadRequest{Method: "GET", Path: "/" + reply.Text("code")})
			}
		}
		if len(targets) == 0 {
			return nil, errors.New("Could not create test links")
		}
		return targets, nil
	},
	Ok:  func(r lib.Reply) bool { return r.Status == 302 },
	Hit: func(r lib.Reply) bool { return r.Headers["x-cache"] == "HIT" },
}
