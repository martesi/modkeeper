//go:build !server

package main

import (
	"context"

	"github.com/egoist/mygo"
	"github.com/martes/modkeeper/uiapp/locales"
)

// nativeDirectoryPicker owns at most one chooser on the desktop window. Posting
// past the current frame lets GTK paint the chooser without reentering ModKeeper's
// locked Manage Library view. All admission and completion run on the UI thread.
func nativeDirectoryPicker(window func() *mygo.Window) func(context.Context, func(string, error)) {
	var active bool
	return func(ctx context.Context, complete func(string, error)) {
		mygo.App.WhenReady(func() {
			parent := window()
			if ctx.Err() != nil || parent == nil || parent.IsDestroyed() {
				complete("", context.Canceled)
				return
			}
			if active {
				complete("", nil)
				return
			}
			active = true
			defer func() { active = false }()
			finished := false
			finish := func(path string, err error) {
				if !finished {
					finished = true
					complete(path, err)
				}
			}
			off := parent.OnClosed(func() { finish("", context.Canceled) })
			defer off()
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent: parent, Title: locales.LibraryManageSelectDirectory(), Directory: true,
			})
			if len(paths) == 0 {
				finish("", err)
				return
			}
			finish(paths[0], err)
		})
	}
}
