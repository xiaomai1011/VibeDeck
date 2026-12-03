package deck

import (
	"errors"
	"slices"
)

// ResolveHistoricalExample records a local provenance decision. It neither
// deletes data nor binds a GitHub identity. Confirmed rows are archived by the
// normal example retirement transaction; kept rows rejoin the workspace.
func (s *Service) ResolveHistoricalExample(id int64, keep bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == nil {
		return errors.New("工作区还没有加载完成")
	}
	if err := s.checkWritableLocked(); err != nil {
		return err
	}
	for i, current := range s.state.Projects {
		if current == nil || current.ID != id || current.HistoricalExample != historicalExamplePending {
			continue
		}
		decision := *current
		if keep {
			decision.HistoricalExample = historicalExampleKept
		} else {
			decision.HistoricalExample, decision.Example = historicalExampleConfirmed, true
		}
		next := *s.state
		next.Projects = slices.Clone(next.Projects)
		next.Projects[i] = &decision
		if err := s.commitStateLocked(&next); err != nil {
			return err
		}
		s.settingsRevision++
		s.resetETagsLocked()
		return nil
	}
	return errors.New("此项目已处理或无需核对，请刷新工作区")
}
