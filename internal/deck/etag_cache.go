package deck

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	githubAPIVersion = "2022-11-28"
	etagSchema       = 1
	maxETagEntries   = 4096
	maxETagBytes     = 32 << 20
)

// ETagEntry proves an exact representation; neither it nor its value is persisted.
type ETagEntry struct {
	Key, Endpoint, URL, AuthID, Accept, APIVersion string
	RepoID                                         int64
	ETag, LastModified, ValueHash                  string
	ValuePresent                                   bool
	FetchedAt, LastVerifiedAt                      time.Time
	LastStatus                                     FetchStatus
	body                                           []byte
	links                                          []string
	localValueHash                                 string
}

type etagScope struct {
	endpoint string
	repoID   int64
	branch   string
}

type etagCache map[string]ETagEntry

// A round reads immutable committed entries and stages new entries separately.
// Only the service commit point can publish them.
type etagRound struct {
	authID        string
	previous      etagCache
	previousLocal map[string]string // immutable snapshot of committed field values
	mu            sync.Mutex
	staged        etagCache
	bytes         int
}

func newETagRound(login, token string, previous etagCache) *etagRound {
	return &etagRound{
		authID:   hashValue([]any{strings.ToLower(login), hashValue(token)}),
		previous: previous, staged: make(etagCache),
	}
}

func hashValue(v any) string {
	encoded, err := json.Marshal(v)
	if err != nil {
		panic("unsupported cache hash type")
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func (r *etagRound) entry(path, accept string, scope etagScope) ETagEntry {
	u, err := url.Parse(githubAPI + path)
	if err != nil {
		return ETagEntry{}
	}
	u.RawQuery = u.Query().Encode()
	e := ETagEntry{Endpoint: scope.endpoint, RepoID: scope.repoID, URL: u.String(), AuthID: r.authID,
		Accept: accept, APIVersion: githubAPIVersion}
	e.Key = hashValue([]any{http.MethodGet, e.RepoID, e.Endpoint, e.URL, e.AuthID, e.Accept, e.APIVersion, scope.branch, etagSchema})
	return e
}

func validETag(tag string) bool {
	if len(tag) > 512 {
		return false
	}
	v := strings.TrimPrefix(tag, "W/")
	if len(v) < 2 || v[0] != '"' || v[len(v)-1] != '"' {
		return false
	}
	for i := 1; i < len(v)-1; i++ {
		if v[i] <= 32 || v[i] == '"' || v[i] == 127 {
			return false
		}
	}
	return true
}

func (e ETagEntry) matches(key ETagEntry, validate func([]byte) bool) bool {
	return key.Key != "" && e.Key == key.Key && e.Endpoint == key.Endpoint && e.RepoID == key.RepoID &&
		e.URL == key.URL && e.AuthID == key.AuthID && e.Accept == key.Accept && e.APIVersion == key.APIVersion &&
		e.ValuePresent && validETag(e.ETag) && e.ValueHash == representationHash(e.body, e.links) && validate(e.body)
}

func representationHash(body []byte, links []string) string {
	// Include pagination evidence in the proof, not just the response body.
	return hashValue(struct {
		Body  []byte
		Links []string
	}{body, links})
}

func (e ETagEntry) size() int {
	n := len(e.body)
	for _, link := range e.links {
		n += len(link)
	}
	return n
}

func (r *etagRound) stage(e ETagEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := e.size()
	if len(r.staged) >= maxETagEntries || n > maxETagBytes-r.bytes {
		return
	}
	if _, ok := r.staged[e.Key]; ok {
		return
	}
	// Values passed to callers cannot mutate the committed bytes.
	e.body, e.links = slices.Clone(e.body), slices.Clone(e.links)
	r.staged[e.Key] = e
	r.bytes += n
}

func (r *etagRound) dropRepo(id int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, e := range r.staged {
		if e.RepoID == id {
			delete(r.staged, key)
			r.bytes -= e.size()
		}
	}
}

func etagLocalValues(cache etagCache, projects []*Project) map[string]string {
	byID := make(map[int64]*Project, len(projects))
	for _, p := range projects {
		if p != nil {
			byID[p.ID] = p
		}
	}
	values := make(map[string]string, len(cache))
	for key, entry := range cache {
		if p := byID[entry.RepoID]; p != nil {
			switch entry.Endpoint {
			case "readme":
				values[key] = hashValue(p.Readme)
			case "languages":
				values[key] = hashValue(p.Languages)
			case "commits":
				values[key] = hashValue(commitValue{p.Commits, p.Activity})
			case "releases":
				values[key] = hashValue(p.Releases)
			case "fork-parent", "fork-compare":
				values[key] = hashValue(p.Upstream)
			}
		}
	}
	return values
}

type commitValue struct {
	Commits  []Commit
	Activity []int
}

// finish runs after all workers have drained, on the committing goroutine.
func (r *etagRound) finish(projects []*Project) etagCache {
	for key, value := range etagLocalValues(r.staged, projects) {
		e := r.staged[key]
		e.localValueHash = value
		r.staged[key] = e
	}
	return r.staged
}

func (c *githubClient) fetchRepresentation(ctx context.Context, path, accept string, scope etagScope, validate func([]byte) bool) (FetchResult[[]byte], http.Header) {
	if c.etags == nil || scope.endpoint == "" {
		return c.request(ctx, path, accept)
	}
	r := c.etags
	key := r.entry(path, accept, scope)
	cached, exists := r.previous[key.Key]
	conditional := exists && cached.matches(key, validate)
	if key.RepoID != 0 && r.previousLocal != nil {
		conditional = conditional && cached.localValueHash != "" && r.previousLocal[key.Key] == cached.localValueHash
	}
	etag := ""
	if conditional {
		etag = cached.ETag
	}
	result, headers := c.requestWithETag(ctx, path, accept, etag)
	if ctx.Err() != nil {
		return result, headers
	}
	if result.Meta.Status == FetchNotModified {
		if conditional && !result.Meta.Redirected && cached.matches(key, validate) &&
			(result.Meta.ETag == "" || result.Meta.ETag == cached.ETag) &&
			(len(headers.Values("Link")) == 0 || slices.Equal(headers.Values("Link"), cached.links)) {
			cached.LastVerifiedAt, cached.LastStatus = result.Meta.FetchedAt, FetchNotModified
			r.stage(cached)
			result.Meta.CacheVerified = true
			result.Value = slices.Clone(cached.body)
			return result, http.Header{"Link": slices.Clone(cached.links)}
		}
		// A naked or mismatched 304 earns exactly one unconditional attempt.
		conditional = false // a rejected proof cannot be published again on failure
		retry := func() (FetchResult[[]byte], http.Header) { return c.requestOnce(ctx, path, accept, "") }
		if c.retry != nil {
			result, headers = c.retry.runOnce(ctx, retry)
		} else {
			result, headers = retry()
		}
		if result.Meta.Status == FetchNotModified {
			result.Meta.Status = FetchTransientError
			return result, headers
		}
	}
	if ctx.Err() != nil {
		return result, headers
	}
	if result.Meta.Status == FetchOK && !result.Meta.Redirected && validETag(result.Meta.ETag) && validate(result.Value) && key.Key != "" {
		key.ETag, key.LastModified = result.Meta.ETag, result.Meta.LastModified
		key.body, key.links = result.Value, headers.Values("Link")
		key.ValueHash, key.ValuePresent = representationHash(key.body, key.links), true
		key.FetchedAt, key.LastVerifiedAt, key.LastStatus = result.Meta.FetchedAt, result.Meta.FetchedAt, FetchOK
		r.stage(key)
	} else if conditional && (result.Meta.Status == FetchTransientError || result.Meta.Status == FetchRateLimited) {
		// Retain a previously confirmed value through a temporary error. A future
		// verified 304 can confirm it again; permission/absence never extend it.
		cached.LastStatus = result.Meta.Status
		r.stage(cached)
	}
	return result, headers
}
