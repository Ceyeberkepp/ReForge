package main

// Running physical jobs require an authenticated executor cancellation handshake.
func deploymentActionState(current string, progress int, action string) (string, string, int, bool) {
	switch action {
	case "cancel":
		if current == "queued" || current == "waiting" {
			return "canceled", "Canceled", progress, true
		}
	case "retry":
		if current == "waiting" || current == "failed" || current == "canceled" {
			return "queued", "Queued", 0, true
		}
	}
	return "", "", 0, false
}

func validWorkerHandoff(status *string, progress *int, step *string) bool {
	if status == nil || *status != "waiting" || progress == nil || *progress != 0 || step == nil {
		return false
	}
	return *step == "Waiting for imaging node" || *step == "Imaging node required"
}
