//go:build !js

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestBundledSeedPrivacy(t *testing.T) {
	const (
		owner        = "vibedeck-example"
		firstID      = int64(8800000000000001)
		projectCount = 8
		// Fingerprint the reviewed free text as well as the structured values.
		// Whitespace outside JSON strings can change without affecting it.
		reviewedSHA256 = "287fd2340a5e84ece3527a3adde6a434c98e6edde090160017c98e51542c2dc6"
	)
	var seed seedFile
	if err := unmarshalWorkspace(seedJSON, &seed, false); err != nil {
		t.Fatal("bundled seed does not match the expected schema")
	}
	if seed.Username != owner || len(seed.Projects) != projectCount {
		t.Fatal("bundled seed must contain eight projects in the example namespace")
	}
	ids := make(map[int64]bool)
	names := make(map[string]bool)
	commitIDs := make(map[string]bool)
	slug := regexp.MustCompile(`^demo-[a-z]+(-[a-z]+)*$`)
	commitID := regexp.MustCompile(`^e[0-9a-f]{11}$`)
	for i, p := range seed.Projects {
		if p == nil {
			t.Fatalf("seed record %d is null", i+1)
		}
		// The reserved range fits exactly in a JavaScript Number.
		if p.ID < firstID || p.ID >= firstID+projectCount || ids[p.ID] {
			t.Errorf("seed record %d has an invalid or duplicate example ID", i+1)
		}
		ids[p.ID] = true
		if !slug.MatchString(p.Name) || p.FullName != owner+"/"+p.Name || names[p.Name] {
			t.Errorf("seed record %d has an invalid or duplicate example name", i+1)
		}
		names[p.Name] = true
		baseURL := "https://example.invalid/" + p.FullName
		if p.URL != baseURL || (p.Homepage != "" && p.Homepage != baseURL+"/guide") {
			t.Errorf("seed record %d has a URL outside the example namespace", i+1)
		}
		for _, c := range p.Commits {
			if !commitID.MatchString(c.SHA) || commitIDs[c.SHA] || c.Author != "VibeDeck 示例" || c.URL != baseURL+"/commit/"+c.SHA {
				t.Errorf("seed record %d has a non-example or duplicate commit", i+1)
			}
			commitIDs[c.SHA] = true
		}
		for _, r := range p.Releases {
			if r.URL != baseURL+"/releases/"+r.Tag || !strings.HasPrefix(r.Name, "示例 · ") {
				t.Errorf("seed record %d has a non-example release", i+1)
			}
		}
		checkBundledReadme(t, p, i+1)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, seedJSON); err != nil {
		t.Fatal("bundled seed contains invalid JSON")
	}
	if sum := fmt.Sprintf("%x", sha256.Sum256(compact.Bytes())); sum != reviewedSHA256 {
		t.Fatalf("bundled seed differs from the reviewed fixture. Review all values before updating its SHA-256 to %s", sum)
	}

	state, err := stateFromSeed()
	if err != nil {
		t.Fatal(err)
	}
	if state.User.Login != owner || state.User.AvatarURL != "" || state.Settings.SyncOnStart {
		t.Error("first-launch seed must use the example account without an external avatar or startup sync")
	}
}

func checkBundledReadme(t *testing.T, p *Project, record int) {
	t.Helper()
	if !strings.Contains(p.Readme, "这是 VibeDeck 的虚构示例。") {
		t.Errorf("seed record %d README is missing its fictional-data label", record)
	}
	rendered := RenderReadme(p)
	if rendered == "" {
		t.Errorf("seed record %d README rendered empty", record)
		return
	}
	z := html.NewTokenizer(strings.NewReader(rendered))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return
		case html.StartTagToken, html.SelfClosingTagToken:
			// Plain text markup only. Relative images in particular would
			// become network requests after the app rebases their URLs.
			tag := z.Token()
			switch tag.Data {
			case "h1", "h2", "h3", "p", "ul", "ol", "li", "em", "strong", "code", "pre", "blockquote":
			default:
				t.Errorf("seed record %d README rendered an element outside the text allowlist", record)
			}
			for _, attr := range tag.Attr {
				if attr.Key != "id" {
					t.Errorf("seed record %d README rendered an attribute outside the text allowlist", record)
				}
			}
		}
	}
}

func TestBundledSeedV2RoundTrip(t *testing.T) {
	state, err := stateFromSeed()
	if err != nil {
		t.Fatal(err)
	}
	data, err := encodeWorkspaceV2(state)
	if err != nil {
		t.Fatal(err)
	}
	loaded, version, err := decodeWorkspace(data)
	if err != nil {
		t.Fatal(err)
	}
	if version != 2 || !reflect.DeepEqual(state.Projects, loaded.Projects) {
		t.Fatal("version 2 codec changed the bundled example projects")
	}

	// Check the example's score distribution at its fixed capture date.
	grades := make(map[string]bool)
	stages := make(map[Stage]bool)
	for _, p := range loaded.Projects {
		_, grade, _ := ScoreProject(p, loaded.SyncedAt)
		grades[grade] = true
		stages[p.Stage] = true
		if len(p.Activity) != 12 {
			t.Error("bundled project must show twelve weeks of example activity")
		}
	}
	if len(stages) != len(stageOrder) || len(grades) < 4 {
		t.Fatal("bundled projects must show all stages and varied health grades")
	}
}
