package uiapp

import "errors"

const commandForgeSPTVersions = "ForgeSPTVersions"

type RegistrySPTVersionsProvider interface {
	ForgeSPTVersions() ([]string, error)
}

func (b *rootScreenBackend) ForgeSPTVersions() ([]string, error) {
	provider, ok := b.Backend.(RegistrySPTVersionsProvider)
	if !ok {
		return nil, errors.New("Forge SPT version catalogue is not available")
	}
	return provider.ForgeSPTVersions()
}
