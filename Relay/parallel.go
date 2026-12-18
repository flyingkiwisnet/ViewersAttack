package main

import (
	"context"
	"time"
)

// A media request may beat the frame that reserves its revisions. A newer
// frame is also sufficient because the mod retains every outstanding batch.
// Do not hold the room lock (or a game request slot) while waiting.
func (r *room) awaitManifest(ctx context.Context, f frame) int {
	ctx, cancel := context.WithTimeout(ctx, 650*time.Millisecond)
	defer cancel()
	for {
		r.Lock()
		if !r.live() || r.game.Game != f.Game || f.Raid == "" || r.game.Raid != f.Raid {
			r.Unlock()
			return 409
		}
		if r.game.Sequence >= f.Sequence {
			r.Unlock()
			return 200
		}
		if r.manifestChanged == nil {
			r.manifestChanged = make(chan struct{})
		}
		changed := r.manifestChanged
		r.Unlock()
		select {
		case <-ctx.Done():
			return 425
		case <-changed:
		}
	}
}
