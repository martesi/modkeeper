//go:build js || (!windows && !unix)

package uiapp

type uploadOwnerLock struct{}

func acquireUploadOwnerLock(string) (*uploadOwnerLock, bool, error) { return nil, false, nil }
func (*uploadOwnerLock) Close()                                     {}
