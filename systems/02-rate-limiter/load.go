package ratelimiter

import (
	"errors"
	"strconv"
	"time"

	"sdlab/platform/lib"
)

// loadKeys is how many different clients the load test pretends to be.
const loadKeys = 50

// Load is the traffic of `lab load`: checks for 50 API keys, most of them for two hot keys.
// The hot keys run out of tokens and are limited; the others are not.
var Load = &lib.LoadProfile{
	HitLabel: "limited %",
	Setup: func(send func(method, path string, body any) (lib.Reply, error)) ([]lib.LoadRequest, error) {
		reply, err := send("POST", "/api/rules", map[string]any{
			"name": "load-test", "keyType": "api_key", "routePattern": "/load/*", "capacity": 50, "refillPerSec": 25,
		})
		if err != nil {
			return nil, err
		}
		if reply.Status != 200 && reply.Status != 201 {
			return nil, errors.New("Could not create the load test rule: " + string(reply.Body))
		}
		// Rules reach the other instance within a second.
		time.Sleep(1500 * time.Millisecond)
		var targets []lib.LoadRequest
		for i := range loadKeys {
			targets = append(targets, lib.LoadRequest{Method: "POST", Path: "/api/check",
				Body: map[string]any{"key": "load-user-" + strconv.Itoa(i), "route": "/load/orders"}})
		}
		return targets, nil
	},
	// A refusal is the limiter doing its job. Only failures count as errors.
	Ok:  func(r lib.Reply) bool { return r.Status == 200 || r.Status == 429 },
	Hit: func(r lib.Reply) bool { return r.Status == 429 },
}
