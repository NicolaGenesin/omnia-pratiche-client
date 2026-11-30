//go:build windows && amd64

package praticademo

import "context"

// CaptureDiagnostic returns only closed numeric structural rows for Prauto.
// This helper instance is separate from the writer and discarded after every
// capture, including any private state created by the pinned Vercel CLI.
func CaptureDiagnostic(ctx context.Context) (rows [][5]int, state string) {
	if ctx.Err() != nil {
		return nil, diagnosticPaused
	}
	d, err := openDesktop()
	if err != nil {
		if ctx.Err() != nil {
			return nil, diagnosticPaused
		}
		return nil, diagnosticIncomplete
	}
	defer func() {
		d.Close()
		if ctx.Err() != nil {
			rows, state = nil, diagnosticPaused
		}
	}()
	return captureDiagnostic(ctx, d)
}
