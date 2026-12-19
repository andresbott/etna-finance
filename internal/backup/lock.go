package backup

import (
	"context"
	"fmt"
)

// gate is full while a backup or a restore runs. It is one gate for the process, because the backup task
// and the restore handler work on the same database and the same files. It is a channel and not a mutex,
// so that a waiting backup stops when its task is cancelled.
var gate = make(chan struct{}, 1)

// acquire waits until no other backup or restore runs. Call release at the end.
func acquire(ctx context.Context) (release func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case gate <- struct{}{}:
		return func() { <-gate }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("gave up waiting for another backup or restore: %w", ctx.Err())
	}
}
