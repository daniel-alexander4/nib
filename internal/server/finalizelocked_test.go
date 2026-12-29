package server

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"nib/internal/testpdf"
)

// TestFinalizeSaysADocumentIsLockedAgainstSigning — /pending 891: an encrypted document whose own permissions allow
// no new form field (every encrypted offer measured for 891) is answered 400 with the sentence that says so, through
// Finalize's whole pipeline (signdoc.Native → runSign), not Nib's "cannot sign an encrypted document".
func TestFinalizeSaysADocumentIsLockedAgainstSigning(t *testing.T) {
	ts, _ := startServer(t)
	c, csrf := authedClient(t, ts)
	pdf, _ := testpdf.Form()
	for _, x := range []struct {
		perms model.PermissionFlags
		want  string
	}{
		{model.PermissionsPrint, "do not allow a signature to be added"},
		{model.PermissionsAll &^ 3, "Nib cannot sign an encrypted document"},
	} {
		conf := model.NewAESConfiguration("", "owner", 128)
		conf.Cmd = model.ENCRYPT
		conf.Permissions = x.perms
		var enc bytes.Buffer
		if err := api.Encrypt(context.Background(), bytes.NewReader(pdf), &enc, conf); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("pdf", "doc.pdf")
		fw.Write(enc.Bytes())
		mw.WriteField("params", `{"reason":"Finalized in Nib"}`)
		mw.Close()
		resp := write(t, c, csrf, http.MethodPost, ts.URL+"/api/finalize", mw.FormDataContentType(), &buf)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), x.want) {
			t.Errorf("finalize over an encrypted document (/P %#x) = %d: %s, want 400 saying %q", int(x.perms), resp.StatusCode, body, x.want)
		}
	}
}
