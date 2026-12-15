package dataprovider

import (
	"context"
	"slices"
	"time"

	"github.com/mjun0812/github-metrics/internal/plugins"
)

// Defer implements plugins.Provider.
func (p *Provider) Defer(fixup plugins.Fixup) {
	p.fixupsMu.Lock()
	defer p.fixupsMu.Unlock()
	p.fixups = append(p.fixups, fixup)
}

// RunDeferred runs the fixups Defer queued for an output in format, one
// at a time by stage, then in the order they were queued, skipping
// those whose Formats leave format out. A fixup a running fixup queues
// takes its place by the same order. The engine calls it once every
// plugin has collected its data and before rendering. Each fixup
// handles its own failures; one cut short by a rate limit or a
// canceled ctx leaves its data as collected.
func (p *Provider) RunDeferred(ctx context.Context, format string) {
	p.runMu.Lock()
	defer p.runMu.Unlock()
	for {
		fixup, ok := p.nextFixup()
		if !ok {
			return
		}
		if len(fixup.Formats) > 0 && !slices.Contains(fixup.Formats, format) {
			p.logger.Debug("dataprovider: deferred fixup skipped: the output does not show its data",
				"fixup", fixup.Name, "format", format)
			continue
		}
		start := time.Now()
		fixup.Run(ctx)
		p.logger.Debug("dataprovider: deferred fixup done",
			"fixup", fixup.Name, "elapsed", time.Since(start).Round(time.Millisecond))
	}
}

// nextFixup removes and returns the queued fixup to run next: the first
// queued of the earliest stage. ok is false when none is queued.
func (p *Provider) nextFixup() (fixup plugins.Fixup, ok bool) {
	p.fixupsMu.Lock()
	defer p.fixupsMu.Unlock()
	return plugins.NextFixup(&p.fixups)
}
