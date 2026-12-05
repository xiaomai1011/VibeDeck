package deck

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const maxWorkspaceTransferBytes = 68 << 20

type workspaceExport struct {
	SchemaVersion int             `json:"schemaVersion"`
	AppVersion    string          `json:"appVersion"`
	ExportedAt    time.Time       `json:"exportedAt"`
	State         json.RawMessage `json:"state"`
}

type ImportPreview struct {
	ID           string `json:"id"`
	FileName     string `json:"fileName"`
	ProjectCount int    `json:"projectCount"`
}

type pendingWorkspaceImport struct {
	id      string
	state   *State
	base    workspaceStamp
	expires time.Time
}

func encodeWorkspaceExport(state *State, now time.Time) ([]byte, error) {
	portable := *state
	// A workspace export carries project data, not local credential, desktop
	// preferences, or this machine's directory layout.
	portable.Projects = exportableProjects(state.Projects)
	portable.ExampleArchive = exportableProjects(state.ExampleArchive)
	portable.Settings.AllowExternalToken = false
	portable.Settings.SyncIntervalMinutes = 0
	portable.Settings.CloseToTray = false
	portable.Settings.CloseAction = ""
	portable.Settings.PreferredEditor = ""
	portable.Settings.PreferredTerminal = ""
	portable.Settings.DisableAutoUpdateCheck = false
	portable.Settings.UpdateIncludePrerelease = false
	portable.PublicListProof = nil
	portable.AuthListProof = nil
	portable.CredentialSelection = ""
	data, err := encodeWorkspaceV2(&portable)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(workspaceExport{dataVersion, appVersion, now.UTC(), data}, "", "  ")
}

// exportableProjects copies the project slice and each record, so removing a
// local path never mutates committed state.
func exportableProjects(projects []*Project) []*Project {
	if projects == nil {
		return nil
	}
	out := make([]*Project, len(projects))
	for i, p := range projects {
		if p == nil {
			continue
		}
		copy := *p
		copy.Tags = slices.Clone(p.Tags)
		copy.Topics = slices.Clone(p.Topics)
		copy.Commits = slices.Clone(p.Commits)
		copy.Releases = slices.Clone(p.Releases)
		copy.Activity = slices.Clone(p.Activity)
		copy.Languages = cloneIntMap(p.Languages)
		if p.Fields != nil {
			fields := *p.Fields
			copy.Fields = &fields
		}
		copy.LocalPath = ""
		out[i] = &copy
	}
	return out
}

func decodeWorkspaceExport(data []byte) (*State, error) {
	if len(data) > maxWorkspaceTransferBytes {
		return nil, errors.New("导入文件超过大小限制")
	}
	var wrapper workspaceExport
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&wrapper); err != nil {
		return nil, errors.New("只支持有版本号的 VibeDeck v2 导出；旧 JSON 可查看，但不能自动导入")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, errors.New("导入文件含有额外内容")
	}
	if wrapper.SchemaVersion != dataVersion || wrapper.AppVersion == "" || wrapper.ExportedAt.IsZero() || len(wrapper.State) == 0 {
		return nil, errors.New("导入文件版本或元数据无效；仅支持 VibeDeck v2 导出")
	}
	if !noTransferSecrets(json.NewDecoder(bytes.NewReader(data))) {
		return nil, errors.New("导入文件包含凭据、缓存字段或重复键")
	}
	state, version, err := decodeWorkspace(wrapper.State)
	if err != nil || version != dataVersion {
		return nil, errors.New("导入的工作区结构、数据或版本无效")
	}
	// Local paths describe this machine, never a portable workspace.
	clearLocalPaths(state.Projects)
	clearLocalPaths(state.ExampleArchive)
	if err := validatePortableWorkspaceFields(state); err != nil {
		return nil, err
	}
	state.Settings.AllowExternalToken = false
	state.Settings.SyncIntervalMinutes = 0
	state.Settings.CloseToTray = false
	state.Settings.CloseAction = ""
	// Local desktop tools belong to the importing machine, never to the file.
	state.Settings.PreferredEditor, state.Settings.PreferredTerminal = "", ""
	state.Settings.DisableAutoUpdateCheck = false
	state.Settings.UpdateIncludePrerelease = false
	state.ExamplesClassified = true // do not infer seed provenance from a portable dataset
	state.ExampleReviewVersion = exampleReviewVersion
	state.ImportedIdentityPending = state.AccountID > 0
	state.PublicListProof = nil
	state.AuthListProof = nil
	return state, nil
}

func clearLocalPaths(projects []*Project) {
	for _, p := range projects {
		if p != nil {
			p.LocalPath = ""
		}
	}
}

// Consume tokens instead of unmarshaling a second copy of large README data.
// Comparing normalized object keys also rejects ambiguous duplicate controls.
func noTransferSecrets(d *json.Decoder) bool {
	var walk func(int) bool
	walk = func(depth int) bool {
		if depth > 64 {
			return false
		}
		v, err := d.Token()
		if err != nil {
			return false
		}
		switch v {
		case json.Delim('{'):
			seen := map[string]bool{}
			for d.More() {
				key, err := d.Token()
				text, ok := key.(string)
				if err != nil || !ok {
					return false
				}
				lower := strings.ToLower(text)
				if seen[lower] {
					return false
				}
				seen[lower] = true
				switch strings.NewReplacer("_", "", "-", "").Replace(lower) {
				case "authorization", "token", "accesstoken", "refreshtoken", "githubtoken", "ghtoken", "vibedeckgithubtoken", "credentialselection", "etag", "etags", "authid", "publiclistproof", "authlistproof":
					return false
				}
				if !walk(depth + 1) {
					return false
				}
			}
			v, err = d.Token()
			return err == nil && v == json.Delim('}')
		case json.Delim('['):
			for d.More() {
				if !walk(depth + 1) {
					return false
				}
			}
			v, err = d.Token()
			return err == nil && v == json.Delim(']')
		default:
			return true
		}
	}
	return walk(0)
}

// PreviewImport displays a native file picker; the renderer cannot supply paths.
func (s *Service) PreviewImport(ctx context.Context) (ImportPreview, error) {
	s.mu.Lock()
	err := s.canImportLocked()
	if err == nil {
		s.pendingImport = nil
	}
	s.mu.Unlock()
	if err != nil {
		return ImportPreview{}, err
	}
	path, err := promptImportPath(ctx)
	if err != nil || path == "" {
		return ImportPreview{}, err
	}
	return s.previewImportFile(ctx, path)
}

func (s *Service) canImportLocked() error {
	if s.isolatedPreview || s.store == nil || s.state == nil {
		return errors.New("当前工作区不可导入")
	}
	if s.syncing.Load() {
		return errors.New("请等同步完成后再导入")
	}
	return s.checkWritableLocked()
}

func (s *Service) previewImportFile(ctx context.Context, path string) (ImportPreview, error) {
	if err := ctx.Err(); err != nil {
		return ImportPreview{}, err
	}
	if !strings.EqualFold(filepath.Ext(path), ".json") {
		return ImportPreview{}, errors.New("请选择 VibeDeck JSON 导出文件")
	}
	data, stamp, err := readWorkspaceFileBounded(path, maxWorkspaceTransferBytes)
	if err != nil || stamp.info == nil {
		return ImportPreview{}, errors.New("无法读取导入文件，或文件超过大小限制")
	}
	state, err := decodeWorkspaceExport(data)
	if err != nil {
		return ImportPreview{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.canImportLocked(); err != nil {
		return ImportPreview{}, err
	}
	if err := ctx.Err(); err != nil {
		return ImportPreview{}, err
	}
	p := &pendingWorkspaceImport{id: rand.Text(), state: state, base: s.store.guard.stamp, expires: time.Now().Add(10 * time.Minute)}
	s.pendingImport = p
	return ImportPreview{ID: p.id, FileName: filepath.Base(path), ProjectCount: len(state.Projects)}, nil
}

// ConfirmImport replaces, never merges. Changing the current workspace after
// preview invalidates the confirmation; open the chooser again to continue.
func (s *Service) ConfirmImport(ctx context.Context, id string, replace bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pendingImport
	if p == nil || p.id != id {
		return errors.New("没有匹配的待确认导入")
	}
	s.pendingImport = nil
	if !replace {
		return nil
	}
	if err := s.canImportLocked(); err != nil {
		return err
	}
	if !p.base.equals(s.store.guard.stamp) || time.Now().After(p.expires) {
		return errors.New("工作区已改变或预览已过期，请重新选择导入文件")
	}
	old, stamp, err := readWorkspaceFile(s.path)
	if err != nil || !p.base.equals(stamp) {
		return ErrDataChanged
	}
	if _, err := s.store.backup(ctx, old, ".import.bak-"); err != nil {
		return errors.New("无法备份当前工作区，导入未执行")
	}
	p.state.Settings.CloseToTray = s.state.Settings.CloseToTray
	p.state.Settings.CloseAction = s.state.Settings.CloseAction
	p.state.Settings.PreferredEditor = s.state.Settings.PreferredEditor
	p.state.Settings.PreferredTerminal = s.state.Settings.PreferredTerminal
	p.state.Settings.DisableAutoUpdateCheck = s.state.Settings.DisableAutoUpdateCheck
	p.state.Settings.UpdateIncludePrerelease = s.state.Settings.UpdateIncludePrerelease
	p.state.Settings.SyncIntervalMinutes = s.state.Settings.SyncIntervalMinutes
	p.state.CredentialSelection = disconnectedCredential
	computeHealth(p.state.Projects, time.Now())
	if err := s.store.Save(ctx, p.state); err != nil {
		return err
	}
	s.state = p.state
	s.token = tokenInfo{tokenPolicyResult: tokenPolicyResult{Source: tokenSourceNone}}
	s.settingsRevision++
	s.lastRun = SyncRun{}
	s.resetETagsLocked()
	s.rescheduleAutoSyncLocked()
	return nil
}

func writeWorkspaceExport(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return errors.New("导出不会覆盖已有文件，请选择新的文件名")
	}
	if err != nil {
		return err
	}
	if err := writeSynced(f, data); err != nil {
		_ = os.Remove(path)
		return err
	}
	_ = syncStoreDirectory(filepath.Dir(path))
	return nil
}
