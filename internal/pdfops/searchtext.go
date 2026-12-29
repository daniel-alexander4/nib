package pdfops

import "strings"

// SearchText is each page's text as one string, for a search across a folder of documents (/pending 395, ADR-257):
// DocumentText's runs in the order the page sets them, joined by single spaces. A page that sets no text (a scan, text
// drawn as outlines) is "" and is counted in noText, so a search can say which files it could not read. A document Nib
// holds no password for is ErrEncrypted (the one classifier, `encrypted`).
func SearchText(pdf []byte) (pages []string, noText int, err error) {
	pts, err := DocumentText(pdf)
	if err != nil {
		return nil, 0, asEncrypted(err)
	}
	pages = make([]string, len(pts))
	for i, pt := range pts {
		if pt.NoText {
			noText++
			continue
		}
		parts := make([]string, 0, len(pt.Runs))
		for _, r := range pt.Runs {
			if s := strings.TrimSpace(r.Text); s != "" {
				parts = append(parts, s)
			}
		}
		pages[i] = strings.Join(parts, " ")
	}
	return pages, noText, nil
}
