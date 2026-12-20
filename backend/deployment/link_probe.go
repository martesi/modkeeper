package deployment

import "github.com/martes/modkeeper/backend/linker"

func probeLinkConsumer(l Layout) (linker.Capabilities, error) {
	return linker.Probe(l.LibraryRoot, l.GameRoot, linker.ProbeOptions{
		Mode: linker.LinkMode, Consumer: linker.NativeConsumer,
	})
}
