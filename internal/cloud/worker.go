package cloud

import (
	"fmt"
	"time"
)

const backgroundPublishInterval = 5 * time.Second

// Cloud quota windows are 60 seconds, and CloudRedirect may wait up to two
// windows before retrying. The worker runs off Steam's launch path, so allow
// enough time for the provider to clear a quota stall.
var backgroundPublishTimeout = 6 * time.Minute

type PublishWorkerReport func(*PublishResult, error)

// RunPublishWorker drains queued saves in the background. Provider calls never
// run on Steam's launch path, but each attempt has a bounded deadline that
// covers a provider quota window.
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
