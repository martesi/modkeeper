package screens

import (
	"maps"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

// The reference history rows sit on 1.4× body leading and 4/3× small-text
// leading. Apply that leading only to the history rows, leaving the shared
// fonts and every other screen's text metrics untouched.
const (
	taskHistoryBodyLeading  = 1.4
	taskHistorySmallLeading = 4.0 / 3
)

// taskWrappedDetail keeps a complete message in one text node so the
// framework can wrap it without breaking its accessible reading order.
func taskWrappedDetail(theme *ui.Theme, text string) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0)).Role(ui.RoleGroup).Label(text).Children(func() {
		ui.Text(text).Style(s.Width(s.Fill), s.MinWidth(0), s.FontSize(uiapp.Light().FontSmall), s.TextColor(theme.TextMuted), s.LineHeight(taskHistoryBodyLeading))
	})
}

func taskTimestampText(messages locales.Messages, value string) string {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return ""
	}
	return messages.TaskCenterDateTime(parsed.UTC())
}

func (t *TaskCenter) libraryName(libraryID string) string {
	if t.backend == nil {
		return libraryID
	}
	workspace, err := t.backend.GetLibraryWorkspace()
	if err != nil || workspace == nil {
		return libraryID
	}
	for _, library := range workspace.Libraries {
		if library.Summary != nil && library.Summary.ID == libraryID && library.Summary.Name != "" {
			return library.Summary.Name
		}
	}
	return libraryID
}

func (t *TaskCenter) toggleLog(key taskHistoryKey) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.logOpen == nil {
		t.logOpen = make(map[taskHistoryKey]bool)
	}
	t.logOpen[key] = !t.logOpen[key]
	return t.logOpen[key]
}

func (t *TaskCenter) View() {
	c := ui.Current()
	revision := ui.NewSignal(uint64(0))
	refresh := func() {
		c.Post(func() { revision.Set(revision.Peek() + 1) })
	}
	t.mu.Lock()
	if !t.closed {
		t.invalidate = refresh
	}
	t.mu.Unlock()
	if t.bus != nil {
		ui.OnCleanup(t.bus.Observe(func(uiapp.Event) { refresh() }))
	}
	ui.OnCleanup(func() {
		t.mu.Lock()
		t.invalidate = nil
		t.mu.Unlock()
	})
	ui.Dynamic(func() {
		_ = revision.Get()
		t.viewContent(refresh)
	})
}

func (t *TaskCenter) viewContent(refresh func()) {
	c := ui.Current()
	messages := locales.In(c.Locale())
	active := t.activeAttempts()
	traceTasks := make([]map[string]any, 0, len(active))
	for _, task := range active {
		traceTasks = append(traceTasks, map[string]any{
			"taskId": task.TaskID, "libraryId": task.LibraryID,
			"operation": string(task.Operation), "stage": string(task.Stage),
			"completed": task.Completed, "unknown": task.Unknown,
			"percent": task.Percent,
		})
	}
	t.mu.Lock()
	history := append([]logic.TaskHistoryEntry(nil), t.history...)
	latest := t.latest
	latestSucceeded := len(history) > 0 && history[0].Status == "success"
	failure := t.actionFailure
	forgeCancelPending := maps.Clone(t.forgeCancelPending)
	outcomes := maps.Clone(t.outcomes)
	logOpen := maps.Clone(t.logOpen)
	retryable := make(map[taskHistoryKey]bool, len(history))
	for _, entry := range history {
		retryable[historyKey(entry)] = t.canRetryLocked(entry)
	}
	t.mu.Unlock()
	traceHistory := make([]map[string]any, 0, len(history))
	for _, entry := range history {
		traceHistory = append(traceHistory, map[string]any{
			"taskId": entry.TaskID, "libraryId": entry.LibraryID,
			"operation": string(entry.Operation), "status": entry.Status,
		})
	}
	uiapp.JourneyTrace("tasks.state", map[string]any{
		"active": traceTasks, "history": traceHistory, "latest": latest,
	})
	type historyTitle struct{ operation, library, title string }
	titles := make([]historyTitle, len(history))
	titleCounts := make(map[string]int, len(history))
	for i, entry := range history {
		operation := taskOperationText(messages, entry.Operation)
		library := t.libraryName(entry.LibraryID)
		title := messages.TaskCenterHistoryTitle(operation, library)
		titles[i] = historyTitle{operation, library, title}
		titleCounts[title]++
	}
	theme := c.Theme()
	ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(10), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(10), s.Grow(1), s.MinWidth(0), s.Align(s.Baseline)).Children(func() {
				ui.Text(messages.TaskCenterTitle()).Style(s.FontSize(uiapp.Light().FontHeading), s.FontWeight(600))
				ui.Text(messages.TaskCenterDescription()).Style(s.FontSize(uiapp.Light().FontSmall), s.TextColor(s.Palette.TextMuted))
			})
			if len(history) > 0 {
				ui.Button(messages.TaskCenterClearHistory()).Label(messages.TaskCenterClearHistoryLabel()).
					Style(s.Height(32), s.NoShrink(true)).OnClick(func() { t.ClearHistory(); refresh() })
			}
		})
		taskPanel(messages.TaskCenterActive(), func() {
			if len(active) == 1 && active[0].Percent != nil {
				ui.Text(messages.TaskCenterPercent(*active[0].Percent/100)).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.Accent))
			} else if len(active) > 1 {
				ui.Text(messages.TaskCenterActiveCount(len(active))).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
		}, func() {
			if len(active) == 0 {
				ui.Row().Style(s.Width(s.Fill), s.Padding(12, 16)).Children(func() {
					status := messages.TaskCenterNoActive()
					if latestSucceeded {
						status = messages.TaskCenterLatestCompleted()
					}
					ui.Text(status).Style(s.FontSize(uiapp.Light().FontBody), s.TextColor(s.Palette.TextMuted))
				})
			}
			for i, task := range active {
				if i > 0 {
					ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
				}
				ui.Column().Key(task.ClientAttemptID).Style(s.Width(s.Fill), s.Gap(10), s.Padding(16)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.Icon(librarySyncIcon).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(s.Palette.Accent))
						operation := taskOperationText(messages, logic.TaskOperation(task.Operation))
						ui.Text(messages.TaskCenterActiveStage(operation, taskStageText(messages, task.Stage))).Style(s.Grow(1), s.MinWidth(0), s.FontWeight(500))
						if cancellableTask(task) {
							forge := task.Operation == models.TaskOperationForgeInstall
							cancel := ui.Button(messages.CommonActionCancel()).Label(messages.TaskCenterCancelTask(operation)).
								Disabled(forge && forgeCancelPending[task.ClientAttemptID]).Style(s.Height(28), s.FontSize(12), s.NoShrink(true))
							uiapp.JourneyTraceElement("tasks.cancel."+task.TaskID, cancel)
							cancel.OnClick(func() {
								if forge {
									if t.backend == nil || !t.beginForgeCancel(task) {
										return
									}
									refresh()
								}
								go func(task uiapp.TaskAttempt) {
									if t.backend != nil {
										if err := t.backend.CancelTask(task.TaskID, task.LibraryID); err != nil {
											t.mu.Lock()
											if forge {
												delete(t.forgeCancelPending, task.ClientAttemptID)
											}
											t.actionFailure = taskActionFailure{err: err, cancel: true}
											t.mu.Unlock()
										}
									}
									refresh()
								}(task)
							})
						}
					})
					for _, item := range logic.SanitizeTaskLogs(taskProgressLogs(task.Logs)) {
						if message := taskLogText(messages, item.Code); message != "" {
							ui.Text(message)
						}
					}
					for _, detail := range outcomes[task.ClientAttemptID].texts(messages, true) {
						ui.Text(detail)
					}
					progress := -1.0
					if task.Percent != nil {
						progress = *task.Percent / 100
					}
					ui.ProgressBar(progress).Style(s.Width(s.Fill), s.Height(6)).Label(messages.TaskCenterProgressWorking())
				})
			}
			if len(active) > 0 && latestSucceeded {
				ui.Row().Style(s.Width(s.Fill), s.Padding(0, 16, 12, 16)).Children(func() {
					ui.Text(messages.TaskCenterLatestCompleted()).Style(s.FontSize(uiapp.Light().FontSmall), s.TextColor(s.Palette.TextMuted))
				})
			}
		})
		taskPanel(messages.TaskCenterRecentHistory(), func() {
			ui.Text(messages.TaskCenterHistoryCount(len(history))).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}, func() {
			if len(history) == 0 {
				ui.Row().Style(s.Width(s.Fill), s.Padding(12, 16)).Children(func() {
					ui.Text(messages.LibraryTaskHistoryEmptyState()).Style(s.TextColor(s.Palette.TextMuted))
				})
			}
			for i, entry := range history {
				if i > 0 {
					ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
				}
				key := historyKey(entry)
				display := titles[i]
				row := display.title
				if titleCounts[row] > 1 {
					row = messages.TaskCenterHistoryEntryName(row, i+1)
				}
				timestamp := taskTimestampText(messages, entry.Timestamp)
				logs := logic.SanitizeTaskLogs(entry.LogTail)
				ui.Column().Key(key).Style(s.Width(s.Fill), s.Gap(4), s.Padding(10, 16)).
					Role(ui.RoleGroup).Label(row).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
						statusIcon, statusColor := taskHistoryIcon(theme, entry.Status)
						ui.Icon(statusIcon).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Margin(2, 0, 0, 0), s.TextColor(statusColor))
						ui.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(0)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Start)).Children(func() {
								ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
									ui.Text(display.title).Style(s.FontWeight(500), s.LineHeight(taskHistoryBodyLeading))
									ui.Row().Style(s.Wrap(true), s.Gap(4), s.Align(s.Baseline)).Children(func() {
										if timestamp != "" {
											ui.Row().Style(s.NoShrink(true)).Children(func() {
												ui.Text(timestamp).Style(s.FontSize(uiapp.Light().FontSmall), s.TextColor(s.Palette.TextMuted), s.LineHeight(taskHistorySmallLeading), s.SingleLine(true))
											})
										}
										ui.Row().Style(s.NoShrink(true)).Children(func() {
											ui.Text(taskStatusText(messages, entry.Status)).Style(s.FontSize(uiapp.Light().FontSmall), s.TextColor(s.Palette.TextMuted), s.LineHeight(taskHistorySmallLeading), s.SingleLine(true))
										})
									})
								})
								if retryable[key] {
									t.mu.Lock()
									busy := t.retrying[key]
									t.mu.Unlock()
									ui.Button(messages.CommonActionRetry()).Label(messages.TaskCenterRetryTask(row)).Disabled(busy).Style(s.Height(28), s.FontSize(12), s.TextColor(s.Palette.Accent), s.NoShrink(true)).OnClick(func() {
										t.mu.Lock()
										if t.retrying == nil {
											t.retrying = make(map[taskHistoryKey]bool)
										}
										t.retrying[key] = true
										t.mu.Unlock()
										refresh()
										go func(key taskHistoryKey) {
											_ = t.retryHistoryRow(key)
											t.mu.Lock()
											delete(t.retrying, key)
											t.mu.Unlock()
											refresh()
										}(key)
									})
								}
							})
							if cause := taskCauseText(messages, entry.Cause); cause != "" {
								ui.Row().Children(func() {
									taskWrappedDetail(theme, cause)
								})
							}
							if len(logs) > 0 {
								t.historyLog(messages, theme, key, row, logs, logOpen[key])
							}
							for _, detail := range outcomes[entry.ClientAttemptID].texts(messages, entry.Cause == "") {
								ui.Text(detail)
							}
						})
						dismissLabel := messages.LibraryTaskHistoryDismiss(display.operation, display.library)
						ui.Row().Style(s.NoShrink(true)).Children(func() {
							ui.ButtonBase().Label(dismissLabel).Tooltip(dismissLabel).Style(s.Width(28), s.Height(28), s.Align(s.Center), s.Justify(s.Center), s.Radius(theme.Radius)).Children(func() {
								ui.Text("×").Style(s.TextColor(s.Palette.TextMuted))
							}).OnClick(func() {
								t.dismissHistoryRow(key)
								refresh()
							})
						})
					})
				})
			}
		})
		if failure.err != nil {
			ui.Text(failure.text(messages))
		}
	})
}

func (t *TaskCenter) historyLog(messages locales.Messages, theme *ui.Theme, key taskHistoryKey, row string, logs []logic.TaskProgressLog, expanded bool) {
	open := ui.NewSignal(expanded)
	label := func() string {
		if open.Get() {
			return messages.TaskCenterHideLog(len(logs))
		}
		return messages.LibraryTaskHistoryLog(len(logs))
	}
	summary := func() string {
		if open.Get() {
			return "▾ " + label()
		}
		return "▸ " + label()
	}
	width := func() float32 { return float32(utf8.RuneCountInString(label()))*7 + 20 }
	ui.ButtonBase().Label(messages.TaskCenterToggleLog(row)).Tooltip(label).Expanded(open.Get).
		Style(s.Justify(s.Start), s.MinWidth(0), s.Width(width), s.Height(18), s.TextColor(s.Palette.TextMuted)).
		Children(func() { ui.Text(summary).Style(s.SingleLine(true), s.Ellipsis("…")) }).
		OnClick(func() { open.Set(t.toggleLog(key)) })
	ui.Show(open.Get, func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 0, 16), s.Gap(4)).Children(func() {
			for _, log := range logs {
				message := taskLogText(messages, log.Code)
				switch log.Level {
				case "warn":
					message = messages.TaskCenterLogWarning(message)
				case "error":
					message = messages.TaskCenterLogError(message)
				}
				ui.Row().Children(func() { taskWrappedDetail(theme, message) })
			}
		})
	})
}

func taskPanel(title string, summary, content func()) {
	c := ui.Current()
	theme := c.Theme()
	ui.Column().Style(s.Width(s.Fill), s.Radius(theme.Radius), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).
		Label(title).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(36), s.Padding(0, 16), s.Gap(8), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Background(s.Palette.
			Text.Alpha(0.015)), s.BorderColor(s.Palette.
			Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(title).Style(s.FontSize(12), s.FontWeight(600))
			summary()
		})
		content()
	})
}

var (
	taskCompletedIcon = libraryIcon(`<circle cx="12" cy="12" r="9"/><path d="m8 12 2.5 2.5L16 9"/>`)
	taskAttentionIcon = libraryIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 8v4m0 4h.01"/>`)
)

func taskHistoryIcon(theme *ui.Theme, status string) (*ui.SVG, s.Color) {
	switch status {
	case "success":
		return taskCompletedIcon, theme.Accent
	case "failure", "partial_failure":
		return taskAttentionIcon, theme.Danger
	default:
		return taskAttentionIcon, theme.TextMuted
	}
}
