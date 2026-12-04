//go:build !darwin

package browserproc

import "context"

func (p ownedOSProcess) StatusWithContext(ctx context.Context) ([]string, error) {
	return p.Process.StatusWithContext(ctx)
}
