//go:build !js

package uiapp

import (
	"context"
	"errors"
)

func (b *desktopBackend) ForgeSPTVersions() ([]string, error) {
	return b.forgeSPTVersions(context.Background())
}

func (b *desktopBackend) forgeSPTVersions(ctx context.Context) ([]string, error) {
	if b.app.Forge == nil {
		return nil, errors.New("Forge service is not available")
	}
	return b.app.Forge.SPTVersions(ctx)
}

func (b desktopRequestBackend) ForgeSPTVersions() ([]string, error) {
	return b.forgeSPTVersions(b.ctx)
}
