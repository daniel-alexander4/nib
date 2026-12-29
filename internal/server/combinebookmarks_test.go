package server

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"testing"

	"nib/internal/pdfops"
	"nib/internal/testpdf"
)

// TestCombineBookmarksEachFileWhenAsked — /pending 402: "Bookmark each file" gives the combined document one top-level
// bookmark per file, named from its file name and opening its first page; without it the result's outline is what the
// merge made (none here). The paired run is the refusal half: a handler that always bookmarks is red.
func TestCombineBookmarksEachFileWhenAsked(t *testing.T) {
	one, _ := testpdf.Text("first")
	two, _ := testpdf.Text("second a", "second b")
	for _, asked := range []bool{true, false} {
		ts, _ := startServer(t)
		c, csrf := authedClient(t, ts)
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		f1, _ := mw.CreateFormFile("file", "Exhibit A.pdf")
		f1.Write(one)
		f2, _ := mw.CreateFormFile("file", "Lease.pdf")
		f2.Write(two)
		if asked {
			mw.WriteField("bookmarks", "1")
		}
		mw.Close()
		resp := write(t, c, csrf, http.MethodPost, ts.URL+"/api/combine", mw.FormDataContentType(), &buf)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("asked=%v: combine = %d", asked, resp.StatusCode)
		}
		pr, _ := c.Get(ts.URL + "/api/pdf")
		got, _ := io.ReadAll(pr.Body)
		pr.Body.Close()
		items, err := pdfops.Outline(got)
		if err != nil {
			t.Fatal(err)
		}
		if !asked {
			if len(items) != 0 {
				t.Errorf("not asked: the combined document has bookmarks %+v", items)
			}
			continue
		}
		if len(items) != 2 || items[0].Title != "Exhibit A" || items[0].Page != 1 || items[1].Title != "Lease" || items[1].Page != 2 {
			t.Errorf("asked: bookmarks %+v, want Exhibit A → 1 and Lease → 2", items)
		}
	}
}
