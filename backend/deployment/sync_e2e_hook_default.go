//go:build !e2e

package deployment

import "context"

func e2eSyncBoundary(context.Context) func(string) error { return nil }
