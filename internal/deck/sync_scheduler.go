package deck

import (
	"context"
	"strings"
	"time"
)

func sanitizeSyncInterval(minutes int) int {
	switch minutes {
	case 15, 30, 60, 180:
		return minutes
	default:
		return 0
	}
}

type scheduledSyncKey struct{}

func scheduledSyncFrom(ctx context.Context) (uint64, bool) {
	generation, ok := ctx.Value(scheduledSyncKey{}).(uint64)
	return generation, ok
}

func (s *Service) cancelAutoSyncLocked() {
	s.syncScheduleGen++
	if s.syncScheduleCancel != nil {
		s.syncScheduleCancel()
		s.syncScheduleCancel = nil
	}
}

func (s *Service) rescheduleAutoSyncLocked() {
	s.cancelAutoSyncLocked()
	if s.workspace == nil || s.workspace.readOnly != nil || s.isolatedPreview || s.state == nil ||
		s.state.exampleMode() || strings.TrimSpace(s.state.Settings.Username) == "" {
		return
	}
	allowed := allowStartupSync
	if s.autoSyncAllowed != nil {
		allowed = s.autoSyncAllowed
	}
	minutes := sanitizeSyncInterval(s.state.Settings.SyncIntervalMinutes)
	if minutes == 0 || !allowed() {
		return
	}
	interval := time.Duration(minutes) * time.Minute
	if s.syncTickerDuration != nil {
		interval = s.syncTickerDuration(minutes)
	}
	if interval <= 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), scheduledSyncKey{}, s.syncScheduleGen))
	s.syncScheduleCancel = cancel
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if ctx.Err() != nil || s.syncing.Load() {
					continue
				}
				_, _ = s.SyncNow(ctx)
			}
		}
	}()
}
