package filesearch

import (
	"context"
	"log"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
)

// ChangeOp mirrors file watch operations decoupled from GUI event loop.
type ChangeOp string

const (
	OpUpsert ChangeOp = "upsert"
	OpRemove ChangeOp = "remove"
	OpRescan ChangeOp = "rescan"
)

// ChangeEvent represents a filesystem change under a watched root.
type ChangeEvent struct {
	Op      ChangeOp
	Path    string
	OldPath string
}

// Watcher observes directory changes and emits incremental ChangeEvents.
type Watcher interface {
	Watch(ctx context.Context, rootPath string, onEvents func([]ChangeEvent)) error
}

// MyGoWatcher uses MyGo's native cross-platform recursive file watcher
// (FSEvents on macOS, ReadDirectoryChangesW on Windows, inotify on Linux).
type MyGoWatcher struct{}

func (MyGoWatcher) Watch(ctx context.Context, rootPath string, onEvents func([]ChangeEvent)) error {
	fw, err := mygo.WatchFiles(ctx, rootPath, mygo.FileWatchOptions{
		Recursive: true,
		Debounce:  250 * time.Millisecond,
	})
	if err != nil {
		return err
	}
	go func() {
		defer fw.Close()
		for {
			batch, err := fw.Next(ctx)
			if err != nil {
				return
			}
			converted := make([]ChangeEvent, 0, len(batch))
			for _, ev := range batch {
				if ev.Op == mygo.FileHint {
					converted = append(converted, ChangeEvent{Op: OpRescan, Path: rootPath})
					continue
				}
				abs := filepath.Join(rootPath, filepath.FromSlash(ev.Path))
				switch ev.Op {
				case mygo.FileRemove:
					converted = append(converted, ChangeEvent{Op: OpRemove, Path: abs})
				case mygo.FileRename:
					oldAbs := ""
					if ev.OldPath != "" {
						oldAbs = filepath.Join(rootPath, filepath.FromSlash(ev.OldPath))
					}
					converted = append(converted, ChangeEvent{Op: OpRemove, Path: oldAbs})
					converted = append(converted, ChangeEvent{Op: OpUpsert, Path: abs})
				default:
					converted = append(converted, ChangeEvent{Op: OpUpsert, Path: abs})
				}
			}
			if len(converted) > 0 {
				onEvents(converted)
			}
		}
	}()
	return nil
}

// PeriodicWatcher provides a lightweight fallback for --web-dev / headless runs
// where MyGo's GUI event loop is not running.
type PeriodicWatcher struct {
	Interval time.Duration
}

func (p PeriodicWatcher) Watch(ctx context.Context, rootPath string, onEvents func([]ChangeEvent)) error {
	interval := p.Interval
	if interval <= 0 {
		interval = 12 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				onEvents([]ChangeEvent{{Op: OpRescan, Path: rootPath}})
			}
		}
	}()
	return nil
}

func (s *Service) startAllWatchers() {
	if s.watcher == nil {
		return
	}
	s.mu.RLock()
	roots := slicesCloneRoots(s.cfg.Roots)
	s.mu.RUnlock()
	for _, r := range roots {
		s.startWatcherForRoot(r)
	}
}

func (s *Service) startWatcherForRoot(root IndexRoot) {
	if s.watcher == nil {
		return
	}
	s.watchMu.Lock()
	if stop, exists := s.watchStops[root.ID]; exists {
		stop()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.watchStops[root.ID] = cancel
	s.watchMu.Unlock()

	err := s.watcher.Watch(ctx, root.Path, func(events []ChangeEvent) {
		s.ApplyEvents(root, events)
	})
	if err != nil {
		log.Printf("filesearch watch %s skipped: %v", root.Path, err)
	}
}

func (s *Service) stopWatcherForRoot(rootID string) {
	s.watchMu.Lock()
	if stop, ok := s.watchStops[rootID]; ok {
		stop()
		delete(s.watchStops, rootID)
	}
	s.watchMu.Unlock()
}

// ApplyEvents applies incremental filesystem deltas to memory index and SQLite.
func (s *Service) ApplyEvents(root IndexRoot, events []ChangeEvent) {
	needRescan := false
	for _, ev := range events {
		switch ev.Op {
		case OpRescan:
			needRescan = true
		case OpRemove:
			if ev.Path != "" {
				s.deletePath(ev.Path)
			}
		case OpUpsert:
			if ev.Path != "" {
				s.upsertPath(ev.Path, root.ID)
			}
		}
	}
	if needRescan {
		_ = s.scanAndSaveRoot(root)
	}
}

func slicesCloneRoots(in []IndexRoot) []IndexRoot {
	out := make([]IndexRoot, len(in))
	copy(out, in)
	return out
}
