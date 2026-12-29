package server

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"nib/internal/pdfops"
	"nib/internal/sign"
)

// handleCombine merges several uploaded PDFs — in the order the client sent them,
// which multipart preserves — into one document and makes it the open document.
// Like an upload it produces a fresh, path-less doc (Save As to keep it), so
// Combine works whether or not a document is already open. The files ride in as
// repeated multipart "file" fields, in the user's chosen order.
func (s *Server) handleCombine(w http.ResponseWriter, r *http.Request) {
	release, ok := s.admitUpload(w, r)
	if !ok {
		return
	}
	defer release()
	cleanup, ok := parseMultipart(w, r, maxPDFBytes)
	if !ok {
		return
	}
	defer cleanup()
	headers := r.MultipartForm.File["file"]
	if len(headers) < 2 {
		httpError(w, http.StatusBadRequest, "choose at least two PDFs or images to combine")
		return
	}
	pdfs := make([][]byte, 0, len(headers))
	files := make([]pdfops.MergedFile, 0, len(headers))
	held := 0
	for _, fh := range headers {
		f, err := fh.Open()
		if err != nil {
			httpError(w, http.StatusBadRequest, "could not read "+fh.Filename)
			return
		}
		// An image is a page like any other, and so is a Word document: the function that opens one converts
		// it here, so its size rule is the opener's (ADR-009). A file Nib does not recognise is left as it came
		// and Combine names it, as it always has; any other refusal is that function's sentence.
		res, err := pdfops.Import(r.Context(), f, fh.Size, fh.Filename, s.combineOptions())
		f.Close()
		var doc []byte
		switch {
		case err == nil:
			doc = res.PDF
		case errors.Is(err, pdfops.ErrNotADocument):
			if doc, err = readFormFile(fh); err != nil {
				httpError(w, http.StatusBadRequest, "could not read "+fh.Filename)
				return
			}
		default:
			writeImportRefusal(w, err, fh.Filename+": ")
			return
		}
		// The byte cap is asked as each document is made, not once at the install: every conversion is held until
		// Combine runs, so N large ones would all be in memory before the ceiling could refuse the first
		// (ADR-008). The combined document is about their sum.
		held += len(doc)
		if err := s.roomToHold(held); err != nil {
			httpError(w, http.StatusConflict, err.Error())
			return
		}
		pdfs = append(pdfs, doc)
		files = append(files, pdfops.MergedFile{Title: strings.TrimSuffix(fh.Filename, filepath.Ext(fh.Filename)), PDF: doc})
	}
	combined, err := pdfops.Combine(pdfs)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "could not combine the PDFs: "+err.Error())
		return
	}
	// One bookmark per file, when asked (/pending 402): the same door as `nib merge --bookmark-per-file`, so a bundle's
	// contents page (Page Functions → Contents page…) lists the files and links each line to its first page.
	if r.FormValue("bookmarks") == "1" {
		if combined, err = pdfops.BookmarkMergedFiles(combined, files); err != nil {
			httpError(w, http.StatusInternalServerError, "could not bookmark the combined files: "+err.Error())
			return
		}
	}
	installed, cerr := s.addDocCapped(&document{path: "", name: "combined.pdf", data: combined, sig: sign.Verify(combined)})
	if cerr != nil {
		httpError(w, http.StatusConflict, cerr.Error())
		return
	}
	resp := s.docResponse(installed)
	writeJSON(w, resp)
}
