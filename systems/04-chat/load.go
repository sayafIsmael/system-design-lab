package chat

import (
	"errors"
	"strconv"

	"sdlab/platform/lib"
)

const loadUsers = 20

// Load is the traffic of `lab load`: creates a group conversation for load test users and sends messages.
var Load = &lib.LoadProfile{
	HitLabel: "persisted %",
	Setup: func(send func(method, path string, body any) (lib.Reply, error)) ([]lib.LoadRequest, error) {
		members := make([]string, 0, loadUsers)
		for i := range loadUsers {
			members = append(members, "load-u-"+strconv.Itoa(i))
		}
		reply, err := send("POST", "/api/conversations", map[string]any{
			"name":    "load-room",
			"members": members,
		})
		if err != nil {
			return nil, err
		}
		if reply.Status != 200 && reply.Status != 201 {
			return nil, errors.New("could not create load test conversation: " + string(reply.Body))
		}
		convID := reply.Text("id")
		var targets []lib.LoadRequest
		for i := range loadUsers {
			targets = append(targets, lib.LoadRequest{
				Method: "POST",
				Path:   "/api/messages",
				Body: map[string]any{
					"conversationId": convID,
					"sender":         members[i],
					"body":           "load ping " + strconv.Itoa(i),
				},
			})
		}
		return targets, nil
	},
	Ok:  func(r lib.Reply) bool { return r.Status == 201 || r.Status == 200 },
	Hit: func(r lib.Reply) bool { return r.Status == 201 },
}
