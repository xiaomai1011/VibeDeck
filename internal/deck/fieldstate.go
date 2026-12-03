package deck

import (
	"fmt"
	"net/http"
	"time"
)

type DataQuality string

const (
	QualityConfirmed     DataQuality = "confirmed"
	QualityStale         DataQuality = "stale"
	QualityUnknown       DataQuality = "unknown"
	QualityNotApplicable DataQuality = "not_applicable"
)

type FieldState struct {
	Quality        DataQuality `json:"quality"`
	Applicable     bool        `json:"applicable"`
	FetchStatus    FetchStatus `json:"fetchStatus,omitempty"`
	HTTPStatus     int         `json:"httpStatus,omitempty"`
	LastAttemptAt  time.Time   `json:"lastAttemptAt,omitzero"`
	LastSuccessAt  time.Time   `json:"lastSuccessAt,omitzero"`
	LastVerifiedAt time.Time   `json:"lastVerifiedAt,omitzero"`
	Message        string      `json:"message,omitempty"`
	RequestID      string      `json:"requestID,omitempty"`
}

type ProjectFieldStates struct {
	Repo      FieldState `json:"repo"`
	Readme    FieldState `json:"readme"`
	Commits   FieldState `json:"commits"`
	Releases  FieldState `json:"releases"`
	Languages FieldState `json:"languages"`
}

func previousFields(p *Project) ProjectFieldStates {
	if p == nil {
		p = &Project{}
	}
	if p.Fields != nil {
		return *p.Fields
	}
	// A v1 success flag cannot prove that any particular endpoint succeeded.
	legacy := func(hasValue bool) FieldState {
		quality := QualityUnknown
		if hasValue {
			quality = QualityStale
		}
		return FieldState{Quality: quality, Applicable: true}
	}
	return ProjectFieldStates{
		Repo: legacy(p.ID != 0), Readme: legacy(p.Readme != ""),
		Commits: legacy(len(p.Commits) > 0 || hasActivity(p.Activity)), Releases: legacy(len(p.Releases) > 0),
		Languages: legacy(len(p.Languages) > 0),
	}
}

func (s FieldState) observe(meta FetchMeta, now time.Time) FieldState {
	at := meta.FetchedAt
	if at.IsZero() {
		at = now
	}
	s.Applicable = true
	s.LastAttemptAt = at
	s.FetchStatus, s.HTTPStatus = meta.Status, meta.HTTPStatus
	if !s.FetchStatus.Valid() {
		s.FetchStatus = FetchUnavailable
	}
	s.Message, s.RequestID = "", ""
	if diagnosticRequestID(meta.RequestID) {
		s.RequestID = meta.RequestID
	}
	switch meta.action() {
	case ActionReplace, ActionMetadataOnly:
		s.Quality, s.LastSuccessAt, s.LastVerifiedAt = QualityConfirmed, at, at
	case ActionNoop, ActionClearConfirmed:
		s.Quality, s.LastVerifiedAt = QualityConfirmed, at
	default:
		if s.Quality == QualityConfirmed || s.Quality == QualityStale {
			s.Quality = QualityStale
		} else {
			s.Quality = QualityUnknown
		}
		s.Message = meta.Message
		if s.Message == "" {
			s.Message = "无法确认 GitHub 数据。"
		}
	}
	return s
}

func (p *Project) readmeNotice() string {
	if p.Fields == nil || p.Fields.Readme.HTTPStatus != http.StatusNotFound || p.Fields.Readme.FetchStatus == FetchAbsentConfirmed {
		return ""
	}
	if p.Readme != "" {
		return "本次未能读取 README，下面是上次保存的内容。若仓库首页仍有 README，请检查令牌是否选中了此仓库并具备 Contents 读取权限。"
	}
	return "GitHub 未返回 README。若仓库首页已有 README，请检查令牌是否选中了此仓库并具备 Contents 读取权限。"
}

// SyncWarning carries only local context and safe diagnostics, never raw bodies or URLs.
type SyncWarning struct {
	RepoID    int64       `json:"repoId,omitempty"`
	Endpoint  string      `json:"endpoint"`
	Status    FetchStatus `json:"status"`
	Message   string      `json:"message"`
	RequestID string      `json:"requestID,omitempty"`
}

func warningFor(id int64, endpoint string, meta FetchMeta) SyncWarning {
	state := (FieldState{}).observe(meta, time.Time{})
	return SyncWarning{RepoID: id, Endpoint: endpoint, Status: state.FetchStatus, Message: state.Message, RequestID: state.RequestID}
}

func (w SyncWarning) text() string {
	message := w.Message
	if w.RequestID != "" {
		message += "（GitHub 请求 ID：" + w.RequestID + "）"
	}
	if w.RepoID != 0 {
		return fmt.Sprintf("仓库 #%d %s (%s)：%s", w.RepoID, w.Endpoint, w.Status, message)
	}
	return w.Endpoint + "：" + message
}

type roundWarnings struct {
	items         []SyncWarning
	count         int
	readmeNotices int
}

func (w *roundWarnings) add(item SyncWarning) {
	w.count++
	if len(w.items) < 20 {
		w.items = append(w.items, item)
	}
}

func (w roundWarnings) text() []string {
	if len(w.items) == 0 {
		return nil
	}
	out := make([]string, len(w.items))
	for i, item := range w.items {
		out[i] = item.text()
	}
	return out
}

func (d repoDetail) warn(id int64, out *roundWarnings) {
	if d.redirected {
		meta := d.moved.Meta
		if meta.Status == FetchMoved {
			meta.Message = "仓库发生重定向，已保留旧内容。"
		}
		item := warningFor(id, "metadata", meta)
		if meta.Status == FetchMoved {
			item.Message = meta.Message
		}
		out.add(item)
		return
	}
	// A validated commit response provides independent evidence that this
	// repository is readable. It cannot establish whether the default branch
	// has an accessible README. Keep the unresolved field in project details.
	quietReadme404 := d.readme.Meta.HTTPStatus == http.StatusNotFound && d.history.Meta.hasRepresentation()
	for _, field := range []struct {
		name string
		meta FetchMeta
	}{
		{"README", d.readme.Meta}, {"languages", d.languages.Meta}, {"commits", d.history.Meta}, {"releases", d.releases.Meta},
	} {
		if field.name == "README" && quietReadme404 {
			out.readmeNotices++
			continue
		}
		if field.meta.Err() != nil {
			item := warningFor(id, field.name, field.meta)
			if field.name == "README" && field.meta.HTTPStatus == http.StatusNotFound {
				item.Message = "GitHub 未返回 README。请在项目详情查看，已有内容会保留。"
			}
			out.add(item)
		}
	}
}

func hasActivity(weeks []int) bool {
	for _, n := range weeks {
		if n != 0 {
			return true
		}
	}
	return false
}

func (p *Project) keepUnknownCollections() {
	if p.Fields == nil {
		return
	}
	if p.Fields.Commits.Quality == QualityUnknown && len(p.Commits) == 0 && !hasActivity(p.Activity) {
		p.Commits, p.Activity = nil, nil
	}
	if p.Fields.Releases.Quality == QualityUnknown && len(p.Releases) == 0 {
		p.Releases = nil
	}
	if p.Fields.Languages.Quality == QualityUnknown && len(p.Languages) == 0 {
		p.Languages = nil
	}
}
