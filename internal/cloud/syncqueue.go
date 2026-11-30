package cloud

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"stm/internal/config"
)

const maxPublishAttempts = 5

type QueuedPublish struct {
	AppID     int    `json:"app_id"`
	QueuedAt  string `json:"queued_at"`
	Attempts  int    `json:"attempts,omitempty"`
	LastError string `json:"last_error,omitempty"`
}

type publishQueue struct {
	Items []QueuedPublish `json:"items"`
}

var publishQueueMu sync.Mutex

func publishQueuePath() string {
	return filepath.Join(config.GetSTMDir(), "cloud-sync-queue.json")
}

func readPublishQueueLocked() (publishQueue, error) {
	data, err := os.ReadFile(publishQueuePath())
	if os.IsNotExist(err) {
		return publishQueue{}, nil
	}
	if err != nil {
		return publishQueue{}, err
	}
	var queue publishQueue
	if err := json.Unmarshal(data, &queue); err != nil {
		return publishQueue{}, fmt.Errorf("malformed cloud sync queue: %w", err)
	}
	return queue, nil
}

func writePublishQueueLocked(queue publishQueue) error {
	dir := filepath.Dir(publishQueuePath())
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(queue, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "cloud-sync-queue-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, publishQueuePath())
}

// QueuePublish records an app whose local save state should be uploaded later.
// Duplicate app IDs keep their original queue time and retry count.
func QueuePublish(appID int) error {
	if appID <= 0 {
		return fmt.Errorf("invalid app ID: %d", appID)
	}
	publishQueueMu.Lock()
	defer publishQueueMu.Unlock()

	queue, err := readPublishQueueLocked()
	if err != nil {
		return err
	}
	for _, item := range queue.Items {
		if item.AppID == appID {
			return nil
		}
	}
	queue.Items = append(queue.Items, QueuedPublish{
		AppID:    appID,
		QueuedAt: strconv.FormatInt(time.Now().Unix(), 10),
	})
	return writePublishQueueLocked(queue)
}

// PendingPublishes returns queued apps that have not exhausted their retries.
func PendingPublishes() ([]QueuedPublish, error) {
	publishQueueMu.Lock()
	defer publishQueueMu.Unlock()

	queue, err := readPublishQueueLocked()
	if err != nil {
		return nil, err
	}
	pending := make([]QueuedPublish, 0, len(queue.Items))
	for _, item := range queue.Items {
		if item.Attempts < maxPublishAttempts {
			pending = append(pending, item)
		}
	}
	return pending, nil
}

// RecordPublishResult removes successful apps and increments failed attempts.
func RecordPublishResult(appID int, success bool, errText string) error {
	publishQueueMu.Lock()
	defer publishQueueMu.Unlock()

	queue, err := readPublishQueueLocked()
	if err != nil {
		return err
	}
	items := make([]QueuedPublish, 0, len(queue.Items))
	for _, item := range queue.Items {
		if item.AppID != appID {
			items = append(items, item)
			continue
		}
		if success {
			continue
		}
		item.Attempts++
		item.LastError = errText
		items = append(items, item)
	}
	queue.Items = items
	return writePublishQueueLocked(queue)
}

// DropPublish removes an app from the queue after repeated failures.
func DropPublish(appID int) error {
	return RecordPublishResult(appID, true, "")
}
