package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// Only whole-record evidence digests are bundled, not the original metadata,
// identifiers or content. Matching one is never proof of example provenance.
var historicalExampleFingerprintsV1 = [...]string{
	"11eecd7c13305c7e7ea304f6aab2790cd3f6ba97a23e30f1b45838372cd27369",
	"46493e2f459de0090d74d9dd570f5f0b538ecfb44dba8d3b964bae2d086b561f",
	"972002eb1b6a5eb386477e7321ea8ddf89461144808e7b70ac5a133d2877bbfc",
	"ba6a7a3eec400ce34287893c6beb307ee17f8e0d886aa0f919782698830ba38f",
	"d1b9ce838833ee36bd407f3245498695116e8ab34bc51b79181ff47a9c18efa0",
	"d21face789096dcf4f8f2c9c02292ed6b75c020afc2787bd9301660ba8baa8af",
	"d8bae48ebae2dbad7e387b22fab316a46e3714bc5081da9bf087a20922c6e390",
	"e0914f3d3b1f2e898488d1c45fa8d7a9d8f21182b35babdc8647bdb11d05140b",
}

func matchesHistoricalExample(p *Project) bool {
	digest := historicalExampleFingerprint(p)
	return digest != "" && slices.Contains(historicalExampleFingerprintsV1[:], digest)
}

// historicalExampleFingerprint canonicalizes the original fetched evidence but
// intentionally excludes README and manual fields (which may have been edited)
// and the derived activity and health values (which could be recomputed).
// Preserve this encoding to keep the v1 fingerprint table usable.
func historicalExampleFingerprint(p *Project) string {
	if p == nil || p.ID <= 0 {
		return ""
	}
	commits := slices.Clone(p.Commits)
	for i := range commits {
		commits[i].Date = commits[i].Date.UTC()
	}
	releases := slices.Clone(p.Releases)
	for i := range releases {
		releases[i].PublishedAt = releases[i].PublishedAt.UTC()
	}
	encoded, err := json.Marshal(struct {
		ID        int64            `json:"id"`
		GitHub    workspaceGitHub  `json:"github"`
		Commits   []Commit         `json:"commits,omitempty"`
		Releases  []Release        `json:"releases,omitempty"`
		Languages map[string]int64 `json:"languages,omitempty"`
	}{
		ID: p.ID, GitHub: canonicalExampleGitHub(workspaceProjectFrom(p).GitHub),
		Commits: commits, Releases: releases, Languages: p.Languages,
	})
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}
