package filelock

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
)

func TestWithLockSerializesConcurrentUpdatesAndLeavesTargetDirClean(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	dir := t.TempDir()
	target := filepath.Join(dir, "counter.txt")

	const workers = 16
	const increments = 10

	var wg sync.WaitGroup
	errs := make(chan error, workers*increments)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < increments; i++ {
				err := WithLock(target, func() error {
					val := 0
					if raw, err := os.ReadFile(target); err == nil {
						parsed, convErr := strconv.Atoi(string(raw))
						if convErr != nil {
							return convErr
						}
						val = parsed
					} else if !os.IsNotExist(err) {
						return err
					}
					return os.WriteFile(target, []byte(strconv.Itoa(val+1)), 0644)
				})
				if err != nil {
					errs <- err
				}
			}
		}()
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("WithLock returned error: %v", err)
	}

	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read counter: %v", err)
	}
	got, err := strconv.Atoi(string(raw))
	if err != nil {
		t.Fatalf("parse counter: %v", err)
	}
	want := workers * increments
	if got != want {
		t.Fatalf("expected counter %d, got %d", want, got)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "counter.txt" {
		t.Fatalf("unexpected files in target dir: %v", entries)
	}
}
