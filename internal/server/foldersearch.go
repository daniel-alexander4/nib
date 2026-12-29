package server

import (
	"context"
	"net/http"
	"strings"
	"time"

	"nib/internal/foldersearch"
)

// folderSearchTime bounds one search: past it the answer is what was found, marked stopped "time".
const folderSearchTime = 2 * time.Minute

// handleFolderSearch is Search a folder… (/pending 395, ADR-257): every PDF under the folder the user names, searched
// for the words, answered with the pages that hold them and every file it could not read with its cause. It reads files
// and writes nothing; what it read stays in memory (`foldersearch`'s cache) until Nib quits.
func (s *Server) handleFolderSearch(w http.ResponseWriter, r *http.Request) {
	dir := expandHome(strings.TrimSpace(r.URL.Query().Get("dir")))
	ctx, cancel := context.WithTimeout(r.Context(), folderSearchTime)
	defer cancel()
	res, err := foldersearch.Search(ctx, dir, r.URL.Query().Get("q"), foldersearch.Options{})
	// Search answers an error only before it reads anything: no words, not a folder, too many words.
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, res)
}
