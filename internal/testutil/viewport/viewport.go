// Package viewport checks that a rendered card keeps its content inside
// the viewport each section reported.
package viewport

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/mjun0812/github-metrics/internal/render"
)

var (
	// rootRe captures the root <svg> dimensions the templates finalize.
	rootRe = regexp.MustCompile(`^<svg\b[^>]*? width="(\d+)" height="(\d+)" viewBox="0 0 \d+ \d+"`)

	// sectionRe matches the nested viewport chrome.WrapSection opens
	// around every section. Its width="100%" resolves to the card width;
	// the viewBox carries the section's self-reported height. The
	// wrapping <g> may carry further attributes (the repository header
	// adds data-template).
	sectionRe = regexp.MustCompile(`(<g data-section="[^"]*"[^>]*><svg xmlns="http://www.w3.org/2000/svg") width="100%"`)
)

// viewportOpen is how every full-width nested viewport starts. Each one
// must be a section sectionRe recognizes, or it would go unchecked.
const viewportOpen = `<svg xmlns="http://www.w3.org/2000/svg" width="100%"`

// margin is how far past the card's right and bottom edges the canvas
// is extended so content escaping the card becomes visible.
const margin = 200

// AssertNotClipped fails when a section draws outside the viewport it
// reported. A nested <svg> clips to its viewport, so content past the
// card width or the section's reported height silently disappears
// instead of overflowing as it would in HTML. The card is rasterized
// twice on an enlarged canvas — once as generated, once with every
// section viewport set to overflow="visible" — and the two rasters must
// be identical.
func AssertNotClipped(t *testing.T, r *render.Resvg, svg []byte) {
	t.Helper()
	root := rootRe.FindSubmatch(svg)
	sections := len(sectionRe.FindAllIndex(svg, -1))
	if root == nil || sections == 0 || sections != bytes.Count(svg, []byte(viewportOpen)) {
		t.Fatalf("card does not have the expected root / section viewport markup")
	}
	var w, h int
	if _, err := fmt.Sscan(string(root[1])+" "+string(root[2]), &w, &h); err != nil {
		t.Fatalf("parse root dimensions: %v", err)
	}
	dims := fmt.Sprintf(` width="%d" height="%d" viewBox="0 0 %d %d"`, w, h, w, h)
	enlarged := bytes.Replace(svg, []byte(dims), fmt.Appendf(nil, ` width="%d" height="%d" viewBox="0 0 %d %d"`,
		w+margin, h+margin, w+margin, h+margin), 1)

	raster := func(viewport string) []byte {
		res, err := r.Resize(context.Background(),
			string(sectionRe.ReplaceAll(enlarged, fmt.Appendf(nil, `$1 %s`, viewport))), render.ResizeOpts{Convert: "png"})
		if err != nil {
			t.Fatalf("Resize(png): %v", err)
		}
		return res.Body
	}
	if !bytes.Equal(raster(fmt.Sprintf(`width="%d"`, w)), raster(fmt.Sprintf(`width="%d" overflow="visible"`, w))) {
		t.Errorf("a section draws outside its viewport (card width %d or its reported height) and is clipped", w)
	}
}
