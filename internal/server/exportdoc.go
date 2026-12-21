package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"nib/internal/exportdoc"
	"nib/internal/gate"
	"nib/internal/pdfops"
	"nib/internal/sign"
)

// handleExportDocument answers POST /api/export/document?format=md|html|txt|docx|odt|epub|pptx&title=&author=&redactionsPending=: the open
// document as a Markdown, HTML, text, Word, OpenDocument or EPUB file, read through the ONE reader (`docmodel/read.Read`, D16) in one pass, with
// what it did not carry in X-Nib-Export (D23). It reads the server's copy: overlay marks and typed field values the
// window has not baked are not in it (W8), and the window says so on the Format line. 422 names a refusal about the
// document; 409 is ADR-004's "not that document" and also the document having changed while it was read.
func (s *Server) handleExportDocument(w http.ResponseWriter, r *http.Request) {
	doc, ok := s.resolveDoc(w, r)
	if !ok {
		return
	}
	formatWord := r.URL.Query().Get("format")
	format, known := exportdoc.Formats[formatWord]
	if !known {
		httpError(w, http.StatusBadRequest, exportdoc.ErrUnknownFormat.Error())
		return
	}
	unapplied, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("redactionsPending")))
	if err != nil || unapplied < 0 {
		unapplied = 0
	}
	// A second request for the same read (the Save dialog asks again for the format it was told to write) names the
	// revision the first answered with; a document that has moved since is refused as ADR-146 refuses a posted operation
	// (/pending 941 #5). None named is last-writer-wins, as for the CLI and a Go test. This is a read, not a commit, so it
	// does not build an `echoedBase` (that is the two posted-bytes routes' alone).
	var want uint64
	named := false
	if v := r.URL.Query().Get("baseRev"); v != "" {
		n, perr := strconv.ParseUint(v, 10, 64)
		if perr != nil {
			httpError(w, http.StatusBadRequest, errBaseRev.Error())
			return
		}
		want, named = n, true
	}
	cover, ok := exportCover(w, r)
	if !ok {
		return
	}
	var data []byte
	var rev uint64
	if !s.snapshotRegistered(w, doc, func() { data, rev = doc.data, doc.rev }) {
		return
	}
	if named && rev != want {
		httpError(w, http.StatusConflict, errDocChanged.Error())
		return
	}
	// doc.data is replaced wholesale and never mutated in place (document.install), so the slice is safe to read
	// outside the lock; `rev` is the count the read was made at, and the answer carries it (X-Nib-Doc-Rev) for a later request to name.
	opts := exportdoc.Options{Title: r.URL.Query().Get("title"), Author: r.URL.Query().Get("author"), Cover: cover}
	res, err := exportdoc.Export(r.Context(), data, formatWord, opts)
	switch {
	case (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) && r.Context().Err() != nil:
		return // the caller went away; nothing is listening for an answer
	case errors.Is(err, pdfops.ErrShuttingDown):
		// Nib is closing (the crop door's one non-context error): not a fact about the document.
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "cause": "busy"})
		return
	case errors.Is(err, exportdoc.ErrTooManySlides):
		writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": "This document has more pages than a presentation Nib writes", "cause": exportdoc.CauseTooManyPages})
		return
	case errors.Is(err, exportdoc.ErrTooLarge):
		writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": "This document's pictures are more than a presentation Nib writes", "cause": exportdoc.CauseTooLarge})
		return
	case errors.Is(err, exportdoc.ErrCover), errors.Is(err, exportdoc.ErrCoverFormat):
		refuseCover(w, err) // Export checks the cover before it reads the document
		return
	case errors.Is(err, exportdoc.ErrUnwritten):
		httpError(w, http.StatusInternalServerError, "could not write the document")
		return
	case err != nil:
		// An encrypted document (`pdfops.ErrEncrypted`) included: the route's one cause for a read that failed.
		writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": "Nib could not read this document's text", "cause": "unreadable"})
		return
	}
	if res.Empty {
		// D9: the refusal names unread glyphs when they are the reason there is nothing to write.
		if exportdoc.Refused(res) == exportdoc.CauseUnreadGlyphs {
			writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": "This document's characters cannot be read as text, so there is nothing to export", "cause": exportdoc.CauseUnreadGlyphs})
			return
		}
		writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": "This document has no text or pictures to export", "cause": "empty"})
		return
	}
	body := res.Body
	moved := false
	if !s.snapshotRegistered(w, doc, func() { moved = doc.rev != rev }) {
		return
	}
	if moved {
		httpError(w, http.StatusConflict, "the document changed while it was being read; export again")
		return
	}
	hdr, err := json.Marshal(exportdoc.FactsOf(res.Report, sign.HasSignatureBlob(data), unapplied))
	if err != nil {
		httpError(w, http.StatusInternalServerError, "could not describe the export")
		return
	}
	w.Header().Set("X-Nib-Export", string(hdr))
	w.Header().Set("X-Nib-Doc-Rev", strconv.FormatUint(rev, 10)) // the count this read was made on (ADR-146)
	w.Header().Set("Content-Type", format.Mime)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body)
}

// maxExportCoverBody bounds the export request's body: one cover picture (exportdoc.MaxCoverBytes) and the multipart
// framing around it.
const maxExportCoverBody = exportdoc.MaxCoverBytes + 64<<10

// exportCover reads the optional cover picture of an export (ADR-250): the multipart field `cover`. It judges nothing:
// `exportdoc.Export` is the one check (EPUB only, `CoverOf`), made before the document is read, and the route answers its
// refusal as a 400 naming why, never the read's 422 "could not read this document's text". No body, or a body with no
// `cover`, is no cover.
func exportCover(w http.ResponseWriter, r *http.Request) (cover []byte, ok bool) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return nil, true
	}
	if r.ContentLength > maxExportCoverBody {
		refuseCover(w, exportdoc.ErrCover)
		return nil, false
	}
	cleanup, ok := parseMultipart(w, r, maxExportCoverBody)
	if !ok {
		return nil, false
	}
	defer cleanup()
	f, _, err := r.FormFile("cover")
	if errors.Is(err, http.ErrMissingFile) {
		return nil, true
	}
	if err != nil {
		refuseCover(w, exportdoc.ErrCover)
		return nil, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, exportdoc.MaxCoverBytes+1))
	if err != nil {
		refuseCover(w, exportdoc.ErrCover)
		return nil, false
	}
	return b, true
}

// refuseCover answers a cover the export will not carry: 400, the sentence, and `cause: cover`.
func refuseCover(w http.ResponseWriter, err error) {
	writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": err.Error(), "cause": "cover"})
}

// handleExportSVG answers POST /api/export/svg?page=N: one page of the open document drawn as an SVG file by poppler's
// pdftocairo (PLAN-import-export P05.S01b, ADR-205). It draws the server's copy, so a mark the window has not baked is
// not in it — the Format line says so, as it does for Document as… (W8). 503 is a missing tool, 422 a refusal about the
// page, 409 ADR-004's "not that document" and also the document having changed while it was drawn.
func (s *Server) handleExportSVG(w http.ResponseWriter, r *http.Request) {
	doc, ok := s.resolveDoc(w, r)
	if !ok {
		return
	}
	page, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("page")))
	if err != nil || page < 1 {
		httpError(w, http.StatusBadRequest, "page must be a page number, 1 or more")
		return
	}
	var data []byte
	var rev uint64
	if !s.snapshotRegistered(w, doc, func() { data, rev = doc.data, doc.rev }) {
		return
	}
	body, err := pdfops.ExportPageSVG(r.Context(), data, page)
	switch {
	case err == nil:
	case errors.Is(err, pdfops.ErrPdftocairoMissing):
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "Nib " + pdfops.ToolPdftocairo.NotFound() + ", so it cannot write an SVG", "cause": "missing-tool"})
		return
	case errors.Is(err, pdfops.ErrSVGPage):
		writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error(), "cause": "page"})
		return
	case errors.Is(err, pdfops.ErrSVGUnreadable), errors.Is(err, pdfops.ErrConvertedTooLarge), errors.Is(err, pdfops.ErrConverterOverMemory):
		writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": "pdftocairo could not draw that page as an SVG", "cause": "unreadable"})
		return
	case errors.Is(err, gate.ErrQueueFull), errors.Is(err, pdfops.ErrShuttingDown):
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "cause": "busy"})
		return
	default:
		httpError(w, http.StatusInternalServerError, "could not write the SVG")
		return
	}
	moved := false
	if !s.snapshotRegistered(w, doc, func() { moved = doc.rev != rev }) {
		return
	}
	if moved {
		httpError(w, http.StatusConflict, "the document changed while it was being drawn; export again")
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body)
}
