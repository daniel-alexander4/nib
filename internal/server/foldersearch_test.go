package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"nib/internal/foldersearch"
	"nib/internal/testpdf"
)

// TestSearchAFolderAnswersThePagesAndTheFilesItCouldNotRead — /pending 395: the route answers the pages that hold the
// words and names a file it could not read; no words and no folder are 400 with the sentence.
func TestSearchAFolderAnswersThePagesAndTheFilesItCouldNotRead(t *testing.T) {
	foldersearch.Forget()
	ts, _ := startServer(t)
	c, _ := authedClient(t, ts)
	dir := t.TempDir()
	doc, _ := testpdf.Text("first page", "the deed of trust is here")
	os.WriteFile(filepath.Join(dir, "deed.pdf"), doc, 0o644)
	os.WriteFile(filepath.Join(dir, "junk.pdf"), []byte("no"), 0o644)

	get := func(dir, q string) *http.Response {
		resp, err := c.Get(ts.URL + "/api/foldersearch?" + url.Values{"dir": {dir}, "q": {q}}.Encode())
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	resp := get(dir, "Deed of  Trust")
	var res foldersearch.Result
	json.NewDecoder(resp.Body).Decode(&res)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(res.Hits) != 1 || res.Hits[0].Page != 2 || filepath.Base(res.Hits[0].Path) != "deed.pdf" {
		t.Fatalf("search = %d %+v, want deed.pdf page 2", resp.StatusCode, res)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].Cause != foldersearch.CauseUnreadable {
		t.Errorf("skipped %+v, want junk.pdf unreadable", res.Skipped)
	}
	for _, bad := range [][2]string{{dir, "  "}, {filepath.Join(dir, "missing"), "deed"}} {
		r := get(bad[0], bad[1])
		r.Body.Close()
		if r.StatusCode != http.StatusBadRequest {
			t.Errorf("dir %q words %q = %d, want 400", bad[0], bad[1], r.StatusCode)
		}
	}
}
