package screens

import (
	"errors"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

func manageLibraryDeletePopover(b libraryManager, s *ManageLibraryState, l *models.LibrarySummary, anchor ui.Element, open *ui.Signal[bool]) {
	c := ui.Current()
	messages := locales.In(c.Locale())
	size := c.Size()
	pending := ui.NewSignal(false)
	alive := true
	ui.OnCleanup(func() { alive = false })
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
		submit := func() {
			s.mu.Lock()
			if s.deleting || s.saving || s.activating || pending.Peek() {
				s.mu.Unlock()
				return
			}
			s.deleting = true
			s.mu.Unlock()
			pending.Set(true)
			c.CloseToast(deleteLibraryToastID)
			input := models.DeleteLibraryInput{LibraryID: l.ID, DeleteFiles: files.Peek()}
			go func() {
				_, err := b.DeleteLibrary(input)
				s.mu.Lock()
				s.deleting = false
				s.mu.Unlock()
				c.Post(func() {
					pending.Set(false)
					open.Set(false)
					if err != nil {
						c.AddToast(ui.Toast{
							ID: deleteLibraryToastID, Title: messages.LibraryManageDeleteFailedTitle(),
							Description: libraryDeleteErrorReason(err), Type: "error", Timeout: -1,
							OnClose: func() {
								if alive && !open.Peek() {
									anchor.Focus()
								}
							},
						})
						return
					}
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
				ui.ButtonBase().Label(func() string {
					if pending.Get() {
						return messages.LibraryManageDeletingLibrary()
					}
					return messages.LibraryManageConfirmDeletion()
				}).Disabled(pending.Get).Busy(pending.Get).Style(
					style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(6),
					style.Height(32), style.Padding(4, 10), style.Radius(4), style.FontSize(12),
					style.Background(style.Palette.Danger), style.TextColor(style.Palette.AccentText),
					style.Hover(style.Background(style.RGBA(168, 35, 21, 1)))).OnClick(submit).Children(func() {
					ui.Show(pending.Get, func() {
						ui.Spinner().Style(style.Width(12), style.Height(12))
						ui.Text(messages.LibraryManageDeletingLibrary())
					})
					ui.Show(func() bool { return !pending.Get() }, func() {
						ui.Text(messages.LibraryManageDeleteConfirm())
					})
				})
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 8})
}

const deleteLibraryToastID = "manage-library-delete-error"

var libraryErrorIcon = libraryIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 7.5v5m0 4h.01"/>`)

// Use MyGo's topmost, window-owned toast layer so the notification outlives the popover.
func manageLibraryToastViewport() {
	c := ui.Current()
	size := c.Size()
	messages := locales.In(c.Locale())
	ui.ToastViewportBase(func(v ui.Element) {
		v.Style(style.Position(style.Absolute), style.Right(16), style.Bottom(16), style.Gap(8),
			style.Width(func() float32 {
				width := size.Get().Width
				if width < 1024 {
					return min(296, width-32)
				}
				return 360
			}))
	}, func(t ui.ToastParts) {
		t.Root.Role(ui.RoleAlert).Description(t.Description).Style(style.Direction(style.Horizontal), style.Align(style.Start), style.Width(style.Fill),
			style.Gap(10), style.Padding(12, 14), style.Radius(8), style.Background(style.Palette.Surface),
			style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Overflow(style.Clip),
			style.Shadow(style.BoxShadow{Y: 6, Blur: 20, Color: style.RGBA(0, 0, 0, 0.18)}))
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(0), style.Width(3), style.Background(style.Palette.Danger))
		ui.Box().Style(style.Width(24), style.Height(24), style.NoShrink(true), style.Align(style.Center),
			style.Justify(style.Center), style.Radius(4), style.Background(style.RGBA(196, 43, 28, .1))).Children(func() {
			ui.Icon(libraryErrorIcon).Style(style.Width(16), style.Height(16), style.TextColor(style.Palette.Danger))
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(t.Title).Style(style.FontSize(13), style.FontWeight(600), style.Width(style.Fill))
			ui.Text(t.Description).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Width(style.Fill))
		})
		t.CloseButton().Label(messages.LibraryManageDismissError()).Style(style.Width(28), style.Height(28), style.NoShrink(true),
			style.Radius(4), style.Align(style.Center), style.Justify(style.Center),
			style.Hover(style.Background(style.RGBA(128, 128, 128, .12)))).Children(func() {
			ui.Icon(registryCloseIcon).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
		})
	})
}

// Keep the reason separate from the toast title and preserve specific backend remedies.
func libraryDeleteErrorReason(err error) string {
	var coded *models.Error
	if errors.As(err, &coded) && coded.Code == models.LibraryBusy {
		return locales.ErrorLibraryBusy()
	}
	return err.Error()
}
