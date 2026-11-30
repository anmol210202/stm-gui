package cloud

import (
	"fmt"
	"time"
)

const backgroundPublishInterval = 5 * time.Second

var backgroundPublishTimeout = 45 * time.Second

type PublishWorkerReport func(*PublishResult, error)

// RunPublishWorker drains queued saves in the background. Provider calls never
// run on Steam's launch path and each attempt has a short bounded deadline.
func RunPublishWorker(stopCh <-chan struct{}, enabled func() bool, report PublishWorkerReport) {
	publish := func() bool {
		if enabled != nil && !enabled() {
			return false
		}
		items, err := PendingPublishes()
		if err != nil || len(items) == 0 {
			return false
		}
		item := items[0]
		res, err := PublishLocalAppWithTimeout(item.AppID, "", backgroundPublishTimeout)
		if err == nil && res != nil && res.Success {
			_ = RecordPublishResult(item.AppID, true, "")
			if report != nil {
				report(res, nil)
			}
			return true
		}

		message := ""
		if res != nil {
			message = res.Message
		}
		if err != nil {
			message = err.Error()
		}
		if message == "" {
			message = "cloud publish failed"
		}
		if item.Attempts+1 >= maxPublishAttempts {
			_ = DropPublish(item.AppID)
			if report != nil {
				report(nil, fmt.Errorf("AppID %d: %s (giving up after %d attempts)", item.AppID, message, item.Attempts+1))
			}
			return true
		}
		_ = RecordPublishResult(item.AppID, false, message)
		return true
	}

	for {
		if !publish() {
			select {
			case <-stopCh:
				return
			case <-time.After(backgroundPublishInterval):
			}
		}
		select {
		case <-stopCh:
			return
		default:
		}
	}
}
