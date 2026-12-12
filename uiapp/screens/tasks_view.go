package screens

import (
	"maps"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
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

// taskWrappedDetail lays a history detail out as words in a wrapping row.
// The line breaks follow the room the entry gives the detail, the way the
// reference paragraphs do, instead of following text measurement alone.
func taskWrappedDetail(c *ui.Context, theme *ui.Theme, text string) {
	ui.Row(c).Wrap().GapX(theme.Space(1)).GapY(theme.Space(1) / 2).Grow(1).MinWidth(0).
		FontSize(uiapp.Light().FontSmall).TextColor(theme.TextMuted).LineHeight(taskHistoryBodyLeading).Label(text).Children(func() {
		for _, word := range strings.Fields(text) {
			ui.Text(c, word)
		}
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

func (t *TaskCenter) toggleLog(key taskHistoryKey) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.logOpen == nil {
		t.logOpen = make(map[taskHistoryKey]bool)
	}
	t.logOpen[key] = !t.logOpen[key]
}

func (t *TaskCenter) View(c *ui.Context) {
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
	if !t.persistence.closed {
		t.persistence.invalidate = c.Invalidate
	}
	storageError := t.persistence.err
	failure := t.actionFailure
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
	ui.Column(c).FillWidth().Gap(16).Children(func() {
		ui.Row(c).FillWidth().Wrap().Gap(10).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Row(c).Wrap().Gap(10).Grow(1).MinWidth(0).AlignItems(ui.Baseline).Children(func() {
				ui.Text(c, messages.TaskCenterTitle()).FontSize(uiapp.Light().FontHeading).FontWeight(600)
				ui.Text(c, messages.TaskCenterDescription()).FontSize(uiapp.Light().FontSmall).TextColor(theme.TextMuted)
			})
			if len(history) > 0 && ui.Button(c, messages.TaskCenterClearHistory()).Label(messages.TaskCenterClearHistoryLabel()).Height(32).Shrink(0).Clicked() {
				t.ClearHistory()
			}
		})
		taskPanel(c, messages.TaskCenterActive(), func() {
			if len(active) == 1 && active[0].Percent != nil {
				ui.Text(c, messages.TaskCenterPercent(*active[0].Percent/100)).FontSize(11).FontWeight(600).TextColor(theme.Accent)
			} else if len(active) > 1 {
				ui.Text(c, messages.TaskCenterActiveCount(len(active))).FontSize(11).TextColor(theme.TextMuted)
			}
		}, func() {
			if len(active) == 0 {
				ui.Row(c).FillWidth().Padding(12, 16).Children(func() {
					status := messages.TaskCenterNoActive()
					if latest != "" {
						status = messages.TaskCenterLatestCompleted()
					}
					ui.Text(c, status).FontSize(uiapp.Light().FontBody).TextColor(theme.TextMuted)
				})
			}
			for i, task := range active {
				if i > 0 {
					ui.Box(c).FillWidth().Height(1).Background(theme.Border)
				}
				ui.Column(c.Key(task.ClientAttemptID)).FillWidth().Gap(10).Padding(16).Children(func() {
					ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, librarySyncIcon).Size(16, 16).Shrink(0).TextColor(theme.Accent)
						operation := taskOperationText(messages, logic.TaskOperation(task.Operation))
						ui.Text(c, messages.TaskCenterActiveStage(operation, taskStageText(messages, task.Stage))).Grow(1).MinWidth(0).FontWeight(500)
						if cancellableTask(task) {
							cancel := ui.Button(c, messages.CommonActionCancel()).Label(messages.TaskCenterCancelTask(operation)).Height(28).FontSize(12).Shrink(0)
							uiapp.JourneyTraceElement("tasks.cancel."+task.TaskID, cancel)
							if cancel.Clicked() {
								go func(task uiapp.TaskAttempt) {
									if t.backend != nil {
										if err := t.backend.CancelTask(task.TaskID, task.LibraryID); err != nil {
											t.mu.Lock()
											t.actionFailure = taskActionFailure{err: err, cancel: true}
											t.mu.Unlock()
										}
									}
									c.Invalidate()
								}(task)
							}
						}
					})
					for _, item := range logic.SanitizeTaskLogs(taskProgressLogs(task.Logs)) {
						if message := taskLogText(messages, item.Code); message != "" {
							ui.Text(c, message)
						}
					}
					for _, detail := range outcomes[task.ClientAttemptID].texts(messages, true) {
						ui.Text(c, detail)
					}
					progress := -1.0
					if task.Percent != nil {
						progress = *task.Percent / 100
					}
					ui.Progress(c, progress).FillWidth().Height(6).Label(messages.TaskCenterProgressWorking())
				})
			}
			if len(active) > 0 && latest != "" {
				ui.Row(c).FillWidth().Padding(0, 16, 12, 16).Children(func() {
					ui.Text(c, messages.TaskCenterLatestCompleted()).FontSize(uiapp.Light().FontSmall).TextColor(theme.TextMuted)
				})
			}
		})
		taskPanel(c, messages.TaskCenterRecentHistory(), func() {
			ui.Text(c, messages.TaskCenterHistoryCount(len(history))).FontSize(11).TextColor(theme.TextMuted)
		}, func() {
			if len(history) == 0 {
				ui.Row(c).FillWidth().Padding(12, 16).Children(func() {
					ui.Text(c, messages.LibraryTaskHistoryEmptyState()).TextColor(theme.TextMuted)
				})
			}
			for i, entry := range history {
				if i > 0 {
					ui.Box(c).FillWidth().Height(1).Background(theme.Border)
				}
				key := historyKey(entry)
				c := c.Key(key)
				display := titles[i]
				row := display.title
				if titleCounts[row] > 1 {
					row = messages.TaskCenterHistoryEntryName(row, i+1)
				}
				timestamp := taskTimestampText(messages, entry.Timestamp)
				logs := logic.SanitizeTaskLogs(entry.LogTail)
				ui.Column(c).FillWidth().Gap(4).Padding(10, 16).
					Role(ui.RoleGroup).Label(row).Children(func() {
					ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
						statusIcon, statusColor := taskHistoryIcon(theme, entry.Status)
						ui.Icon(c, statusIcon).Size(16, 16).Shrink(0).Margin(2, 0, 0, 0).TextColor(statusColor)
						ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
							ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
								ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
									ui.Text(c, display.title).FontWeight(500).LineHeight(taskHistoryBodyLeading)
									ui.Row(c).Wrap().Gap(4).AlignItems(ui.Baseline).Children(func() {
										if timestamp != "" {
											ui.Row(c).Shrink(0).Children(func() {
												ui.Text(c, timestamp).FontSize(uiapp.Light().FontSmall).TextColor(theme.TextMuted).LineHeight(taskHistorySmallLeading).SingleLine()
											})
										}
										ui.Row(c).Shrink(0).Children(func() {
											ui.Text(c, taskStatusText(messages, entry.Status)).FontSize(uiapp.Light().FontSmall).TextColor(theme.TextMuted).LineHeight(taskHistorySmallLeading).SingleLine()
										})
									})
								})
								if retryable[key] {
									t.mu.Lock()
									busy := t.retrying[key]
									t.mu.Unlock()
									if ui.Button(c, messages.CommonActionRetry()).Label(messages.TaskCenterRetryTask(row)).Disabled(busy).Height(28).FontSize(12).TextColor(theme.Accent).Shrink(0).Clicked() {
										t.mu.Lock()
										if t.retrying == nil {
											t.retrying = make(map[taskHistoryKey]bool)
										}
										t.retrying[key] = true
										t.mu.Unlock()
										go func(key taskHistoryKey) {
											_ = t.retryHistoryRow(key)
											t.mu.Lock()
											delete(t.retrying, key)
											t.mu.Unlock()
											c.Invalidate()
										}(key)
									}
								}
							})
							if cause := taskCauseText(messages, entry.Cause); cause != "" {
								ui.Row(c).Children(func() {
									taskWrappedDetail(c, theme, cause)
								})
							}
							if len(logs) > 0 {
								label := messages.LibraryTaskHistoryLog(len(logs))
								caret := "▸"
								if logOpen[key] {
									label = messages.TaskCenterHideLog(len(logs))
									caret = "▾"
								}
								summary := caret + " " + label
								if ui.ButtonBase(c).Label(messages.TaskCenterToggleLog(row)).Tooltip(label).
									Justify(ui.Start).MinWidth(0).Size(float32(utf8.RuneCountInString(label))*7+20, 18).TextColor(theme.TextMuted).
									Children(func() { ui.Text(c, summary).SingleLine().Ellipsis("…") }).Clicked() {
									t.toggleLog(key)
								}
								if logOpen[key] {
									ui.Row(c).FillWidth().Padding(0, 0, 0, 16).Children(func() {
										ui.Column(c).FillWidth().Gap(4).Children(func() {
											for _, log := range logs {
												message := taskLogText(messages, log.Code)
												if log.Level == "warn" {
													message = messages.TaskCenterLogWarning(message)
												} else if log.Level == "error" {
													message = messages.TaskCenterLogError(message)
												}
												ui.Row(c).Children(func() {
													taskWrappedDetail(c, theme, message)
												})
											}
										})
									})
								}
							}
							for _, detail := range outcomes[entry.ClientAttemptID].texts(messages, entry.Cause == "") {
								ui.Text(c, detail)
							}
						})
						dismissLabel := messages.LibraryTaskHistoryDismiss(display.operation, display.library)
						ui.Row(c).Shrink(0).Children(func() {
							if ui.ButtonBase(c).Label(dismissLabel).Tooltip(dismissLabel).Size(28, 28).Center().Radius(theme.Radius).Children(func() {
								ui.Text(c, "×").TextColor(theme.TextMuted)
							}).Clicked() {
								t.dismissHistoryRow(key)
							}
						})
					})
				})
			}
		})
		if storageError != nil {
			ui.Text(c, messages.TaskCenterHistorySaveError(storageError.Error())).TextColor(theme.Danger)
			if ui.Button(c, messages.TaskCenterRetrySavingHistory()).Clicked() {
				t.mu.Lock()
				t.queueHistorySaveLocked()
				t.mu.Unlock()
			}
		}
		if failure.err != nil {
			ui.Text(c, failure.text(messages))
		}
	})
}

func taskPanel(c *ui.Context, title string, summary, content func()) {
	theme := c.Theme()
	ui.Column(c).FillWidth().Radius(theme.Radius).Background(theme.Surface).Border(1, theme.Border).
		Label(title).Children(func() {
		ui.Row(c).FillWidth().Height(36).Padding(0, 16).Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween).
			Background(theme.Text.Alpha(0.015)).BorderWidth(0, 0, 1, 0).BorderColor(theme.Border).Children(func() {
			ui.Text(c, title).FontSize(12).FontWeight(600)
			summary()
		})
		content()
	})
}

var (
	taskCompletedIcon = libraryIcon(`<circle cx="12" cy="12" r="9"/><path d="m8 12 2.5 2.5L16 9"/>`)
	taskAttentionIcon = libraryIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 8v4m0 4h.01"/>`)
)

func taskHistoryIcon(theme *ui.Theme, status string) (*ui.SVG, ui.Color) {
	switch status {
	case "success":
		return taskCompletedIcon, theme.Accent
	case "failure", "partial_failure":
		return taskAttentionIcon, theme.Danger
	default:
		return taskAttentionIcon, theme.TextMuted
	}
}
