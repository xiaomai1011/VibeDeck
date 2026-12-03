package deck

import "time"

type FetchStatus string

const (
	FetchOK              FetchStatus = "ok"
	FetchNotModified     FetchStatus = "not_modified"
	FetchAbsentConfirmed FetchStatus = "absent_confirmed"
	FetchUnauthorized    FetchStatus = "unauthorized"
	FetchForbidden       FetchStatus = "forbidden"
	FetchRateLimited     FetchStatus = "rate_limited"
	FetchTransientError  FetchStatus = "transient_error"
	FetchUnavailable     FetchStatus = "unavailable"
	FetchEmptyConfirmed  FetchStatus = "empty_confirmed"
	FetchMoved           FetchStatus = "moved"
)

type DataAction string

const (
	ActionReplace         DataAction = "replace"
	ActionKeep            DataAction = "keep"
	ActionClearConfirmed  DataAction = "clear_confirmed"
	ActionMarkUnavailable DataAction = "mark_unavailable"
	ActionMetadataOnly    DataAction = "metadata_only"
	ActionNoop            DataAction = "noop"
)

func (s FetchStatus) Valid() bool {
	switch s {
	case FetchOK, FetchNotModified, FetchAbsentConfirmed, FetchUnauthorized,
		FetchForbidden, FetchRateLimited, FetchTransientError, FetchUnavailable,
		FetchEmptyConfirmed, FetchMoved:
		return true
	default:
		return false
	}
}

func (s FetchStatus) IsAuthoritative() bool { return s.DefaultAction() != ActionKeep }

// A bare NotModified is not authoritative without the cache proof introduced in A2.
func (s FetchStatus) DefaultAction() DataAction {
	switch s {
	case FetchOK:
		return ActionReplace
	case FetchAbsentConfirmed, FetchEmptyConfirmed:
		return ActionClearConfirmed
	case FetchMoved:
		return ActionMetadataOnly
	default:
		return ActionKeep
	}
}

type FetchMeta struct {
	Status        FetchStatus
	HTTPStatus    int
	ETag          string
	LastModified  string
	RetryAfter    time.Duration
	RateResetAt   time.Time
	Location      string // diagnostic only; not used to construct requests
	Message       string // fixed, user-safe message
	RequestID     string // shown only if it matches GitHub's diagnostic ID format
	FetchedAt     time.Time
	CacheVerified bool // only set after checking context, validator and representation hash
	Redirected    bool
}

func (m FetchMeta) hasRepresentation() bool {
	return m.Status == FetchOK || (m.Status == FetchNotModified && m.CacheVerified)
}

func (m FetchMeta) action() DataAction {
	if m.Status == FetchNotModified && m.CacheVerified {
		return ActionNoop
	}
	return m.Status.DefaultAction()
}

type FetchResult[T any] struct {
	Meta  FetchMeta
	Value T
}

type fetchError struct{ Meta FetchMeta }

func (m FetchMeta) Err() error {
	if m.action() != ActionKeep {
		return nil
	}
	if !m.Status.Valid() {
		m.Status = FetchUnavailable
	}
	return &fetchError{Meta: m}
}

func (e *fetchError) Error() string {
	message := e.Meta.Message
	if message == "" {
		message = "无法确认 GitHub 数据。"
	}
	if diagnosticRequestID(e.Meta.RequestID) {
		message += "（GitHub 请求 ID：" + e.Meta.RequestID + "）"
	}
	return message
}

// mapFetch converts a successful representation without losing its HTTP metadata.
func mapFetch[T, U any](in FetchResult[T], convert func(T) U) FetchResult[U] {
	out := FetchResult[U]{Meta: in.Meta}
	if in.Meta.hasRepresentation() {
		out.Value = convert(in.Value)
	}
	return out
}
