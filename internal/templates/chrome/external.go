package chrome

import (
	"context"
	"fmt"

	"github.com/mjun0812/github-metrics/internal/templates"
)

// ExternalSections renders the sections of the enabled external
// plugins, such as WASM plugins, in the order Data.ExternalPlugins
// lists them. Each body is wrapped by WrapSection and carries the
// plugin dispatcher's class / data-plugin attributes. A section that
// fails to render is logged and left out, so one plugin cannot break
// the card.
func ExternalSections(ctx context.Context, pc *templates.PartialContext) []StackedSection {
	if pc == nil || pc.Data == nil {
		return nil
	}
	var sections []StackedSection
	for _, slug := range pc.Data.ExternalPlugins() {
		renderer, ok := templates.ExternalRenderer(pc, slug)
		if !ok {
			continue
		}
		body, height, err := renderer.RenderSVG(ctx)
		if err != nil {
			if pc.Logger != nil {
				pc.Logger.Warn("external plugin section left out", "plugin", slug, "err", err)
			}
			continue
		}
		if body == "" || height <= 0 {
			continue
		}
		sections = append(sections, StackedSection{
			Markup: WrapSection(slug, height, body),
			Height: height,
			Attrs:  fmt.Sprintf(` class="plugin-%s" data-plugin="%s"`, escapeXML(slug), escapeXML(slug)),
		})
	}
	return sections
}
