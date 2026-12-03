//go:build !darwin && !linux

package webcap

import "context"

var capturePublishLock = make(chan struct{}, 1)

func lockCaptureDirectory(ctx context.Context, _ string) (func(), error) {
	select {
	case capturePublishLock <- struct{}{}:
		return func() { <-capturePublishLock }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
