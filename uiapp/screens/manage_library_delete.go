package screens

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

func manageLibraryDeletePopover(b libraryManager, s *ManageLibraryState, l *models.LibrarySummary, anchor ui.Element, open *ui.Signal[bool], failure *ui.Signal[string]) {
	c := ui.Current()
	messages := locales.In(c.Locale())
	size := c.Size()
	pending := ui.NewSignal(false)
	anchor.OnClick(func() {
		if !pending.Peek() {
			open.Set(!open.Peek())
		}
	})
	// Escape and outside presses cannot cancel a deletion already sent to the backend.
	ui.Watch(open.Get, func(value, previous bool) {
		if previous && !value && pending.Peek() {
			open.Set(true)
		}
	})
	ui.Popover(anchor, open, func(panel ui.Element) {
		files := ui.NewSignal(false)
		ui.OnCleanup(func() { failure.Set("") })
		submit := func() {
			s.mu.Lock()
			if s.deleting || s.saving || s.activating || pending.Peek() {
				s.mu.Unlock()
				return
			}
			s.deleting = true
			s.mu.Unlock()
			pending.Set(true)
			failure.Set("")
			input := models.DeleteLibraryInput{LibraryID: l.ID, DeleteFiles: files.Peek()}
			go func() {
				_, err := b.DeleteLibrary(input)
				s.mu.Lock()
				s.deleting = false
				s.mu.Unlock()
				c.Post(func() {
					pending.Set(false)
					if err != nil {
						failure.Set(manageLibraryActionMessage(err))
						return
					}
					open.Set(false)
					s.Refresh()
				})
				s.notifyAsyncCompletionForTesting("delete-library", err)
			}()
		}
		title := messages.LibraryManageDeleteLibraryTitle(l.Name)
		panel.Role(ui.RoleDialog).Label(title).Style(style.Width(func() float32 {
			if size.Get().Width < 1024 {
				return 248
			}
			return 288
		}), style.Padding(14), style.Gap(10), style.Radius(8)).Children(func() {
			ui.Text(title).
				Style(style.FontWeight(600), style.FontSize(13), style.Width(style.Fill), style.SingleLine(true), style.Ellipsis("…")).TooltipTruncated()
			ui.Text(messages.LibraryManageDeleteLibraryDescription()).Style(style.Width(style.Fill), style.FontSize(12))
			ui.Checkbox(files, messages.LibraryManageDeleteLibraryFiles()).Disabled(pending.Get)
			ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8), style.Wrap(true)).Children(func() {
				ui.Button(messages.CommonActionCancel()).
					Label(messages.LibraryManageCancelDeletion()).Style(style.Height(32), style.FontSize(12), style.Padding(4, 10)).AutoFocus().Disabled(pending.Get).OnClick(func() { open.Set(false) })
				ui.Button(messages.LibraryManageDeleteConfirm()).
					Label(messages.LibraryManageConfirmDeletion()).AccessDisabled(pending.Get).
					Style(
						style.Height(32), style.Padding(4, 10), style.FontSize(12),
						style.Background(style.RGBA(196, 43, 28, 1)), style.TextColor(style.RGBA(255, 255, 255, 1)),
						style.Hover(style.Background(style.RGBA(168, 35, 21, 1)))).OnClick(submit)
			})
		})
		ui.Show(func() bool { return failure.Get() != "" }, func() {
			ui.Overlay(func() {
				ui.Row().Role(ui.RoleAlert).Label(failure.Get).
					Style(style.Position(style.Absolute), style.Right(16), style.Bottom(16), style.Width(func() float32 {
						if size.Get().Width < 1024 {
							return 296
						}
						return 360
					}), style.Gap(8), style.Padding(8, 12), style.Align(style.Center),
						style.Radius(8), style.Background(style.Palette.Surface), style.BorderWidth(1, 1, 1, 3), style.BorderColor(style.Palette.Danger)).Children(func() {
					ui.Text(failure.Get).Style(style.FontSize(12), style.Grow(1), style.MinWidth(0), style.MaxLines(2), style.Ellipsis("…")).TooltipTruncated()
					ui.Button("×").Label(messages.LibraryManageDismissError()).
						Style(style.Height(28), style.Width(28), style.Padding(0)).OnClick(func() { failure.Set("") })
				})
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 8})
}
