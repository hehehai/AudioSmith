package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hehehai/AudioSmith/internal/catalog"
)

func TestHubRejectsMaliciousSHAAndBlobTraversal(t *testing.T) {
	victimDir := filepath.Join(t.TempDir(), "victim")
	if err := os.MkdirAll(victimDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(victimDir, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("do not touch"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Malicious info.SHA values (path traversal, short, non-hex, whitespace, empty)
	for _, badSHA := range []string{
		"",
		"../../../../../tmp/victim",
		"../victim",
		"main",
		strings.Repeat("z", 40),
		strings.Repeat("a", 39),
		strings.Repeat("a", 65),
		strings.Repeat("a", 40) + "\n",
		strings.Repeat("a", 20) + "/" + strings.Repeat("b", 19),
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{
				"id":  "org/evil",
				"sha": badSHA,
				"siblings": []map[string]any{
					{"rfilename": "config.json", "blobId": strings.Repeat("a", 40), "size": 2},
				},
			})
		}))
		c := New(Options{CacheDir: t.TempDir(), Endpoints: []string{srv.URL}, Official: srv.URL, HTTPClient: srv.Client()})
		_, err := c.Plan(context.Background(), catalog.Entry{ID: "evil", Repo: "org/evil"})
		srv.Close()
		if err == nil {
			t.Errorf("Plan accepted malicious info.SHA %q", badSHA)
		}
	}

	// 2. Malicious blobId and lfs.sha256 values
	for _, badBlob := range []string{
		"",
		"../../../victim",
		"sub/blob",
		`sub\blob`,
		"not-a-hex-hash",
		strings.Repeat("g", 64),
		strings.Repeat("a", 40) + " ",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{
				"id":  "org/evil-blob",
				"sha": testCommit,
				"siblings": []map[string]any{
					{"rfilename": "config.json", "blobId": badBlob, "size": 2},
				},
			})
		}))
		c := New(Options{CacheDir: t.TempDir(), Endpoints: []string{srv.URL}, Official: srv.URL, HTTPClient: srv.Client()})
		_, err := c.Plan(context.Background(), catalog.Entry{ID: "evil", Repo: "org/evil-blob"})
		srv.Close()
		if err == nil {
			t.Errorf("Plan accepted malicious blobId %q", badBlob)
		}

		srvLFS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{
				"id":  "org/evil-lfs",
				"sha": testCommit,
				"siblings": []map[string]any{
					{"rfilename": "weights.bin", "blobId": strings.Repeat("b", 40), "size": 4, "lfs": map[string]any{"sha256": badBlob, "size": 4}},
				},
			})
		}))
		cLFS := New(Options{CacheDir: t.TempDir(), Endpoints: []string{srvLFS.URL}, Official: srvLFS.URL, HTTPClient: srvLFS.Client()})
		_, err = cLFS.Plan(context.Background(), catalog.Entry{ID: "evil-lfs", Repo: "org/evil-lfs"})
		srvLFS.Close()
		if err == nil {
			t.Errorf("Plan accepted malicious lfs.sha256 %q", badBlob)
		}
	}

	// 3. linkSnapshot refuses traversal directly and leaves victim directory untouched.
	repoDir := filepath.Join(t.TempDir(), "models--org--evil")
	if err := linkSnapshot(repoDir, "../../victim", []remoteFile{{File: catalog.File{Path: "a.bin"}, blob: strings.Repeat("a", 40)}}); err == nil {
		t.Error("linkSnapshot accepted traversal commit")
	}
	if err := linkSnapshot(repoDir, testCommit, []remoteFile{{File: catalog.File{Path: "a.bin"}, blob: "../../victim"}}); err == nil {
		t.Error("linkSnapshot accepted traversal blob")
	}
	if err := linkSnapshot(repoDir, testCommit, []remoteFile{{File: catalog.File{Path: "../../escape.bin"}, blob: strings.Repeat("a", 40)}}); err == nil {
		t.Error("linkSnapshot accepted traversal file path")
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "do not touch" {
		t.Fatalf("victim sentinel altered: err=%v data=%q", err, data)
	}
}

func TestHubAcceptsValid40And64HexHashes(t *testing.T) {
	for _, valid := range []string{
		strings.Repeat("a", 40),
		strings.Repeat("A", 40),
		strings.Repeat("0123456789abcdef", 4),
		strings.Repeat("0123456789ABCDEF", 4),
	} {
		if !isValidHash(valid) {
			t.Errorf("isValidHash(%q) = false, want true", valid)
		}
	}
	// Non-LFS Git blob (40 hex) pinned with 64-hex catalogue SHA256 (af0816e compatibility).
	h := newFakeHub(t)
	cfg := h.files["config.json"]
	c := New(Options{CacheDir: t.TempDir(), Endpoints: []string{h.srv.URL}, Official: h.srv.URL, HTTPClient: h.srv.Client()})
	e := catalog.Entry{
		ID:    "compat",
		Repo:  h.repo,
		Files: []catalog.File{{Path: "config.json", Size: int64(len(cfg)), SHA256: sha(cfg)}},
	}
	if err := c.Download(context.Background(), e, nil); err != nil {
		t.Fatalf("Download valid non-LFS pinned file: %v", err)
	}
}
