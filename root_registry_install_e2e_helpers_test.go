//go:build e2e && !server

package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func waitForStartedArchiveDropTaskID(t *testing.T, tester *ui.Tester, fixture *testkit.Fixture, cursor int, libraryID string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		for _, event := range fixture.Events.Events()[cursor:] {
			progress := event.Progress
			if event.Kind == "progress" && progress.LibraryID == libraryID &&
				progress.Operation == models.TaskOperationInstall && progress.Kind == models.TaskProgressStarted &&
				strings.HasPrefix(progress.TaskID, "drop-") {
				return progress.TaskID
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("real archive drop did not start a distinct install task: events=%+v", fixture.Events.Events()[cursor:])
	return ""
}

func waitForRegistryInstallUIWork(t *testing.T, state *screens.RegistryState) {
	t.Helper()
	if state == nil {
		t.Fatal("production Registry screen was not registered")
	}
	if err := drainRegistryInstallUIWork(state, 10*time.Second); err != nil {
		t.Fatalf("Registry UI requests/actions did not drain: %v", err)
	}
}

func drainRegistryInstallUIWork(state *screens.RegistryState, timeout time.Duration) error {
	if state == nil {
		return fmt.Errorf("Registry screen state is nil")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return state.WaitForAsyncWorkForTesting(ctx)
}

func waitForRegistryInstallUIWorkForCleanup(rootInitializationStarted bool, state *screens.RegistryState) error {
	if state == nil {
		if !rootInitializationStarted {
			return nil
		}
		return fmt.Errorf("root initialization started but Registry state is not available")
	}
	return state.WaitForAsyncWorkForTesting(context.Background())
}

func registryInstallLibraryName(t *testing.T, workspace *models.LibraryWorkspace, libraryID string) string {
	t.Helper()
	if workspace != nil {
		for _, library := range workspace.Libraries {
			if library.Summary != nil && library.Summary.ID == libraryID {
				return library.Summary.Name
			}
		}
	}
	t.Fatalf("workspace has no library name for active library %q", libraryID)
	return ""
}

func assertRootArchiveDropPayload(t *testing.T, workspace models.LibraryWorkspace, libraryID, archiveName string) {
	t.Helper()
	var installed *models.ModSummary
	count := 0
	for i := range workspace.ModsByLibraryID[libraryID] {
		mod := &workspace.ModsByLibraryID[libraryID][i]
		if mod.Name == archiveName && mod.LibraryID == libraryID && mod.InstalledPath != nil {
			installed = mod
			count++
		}
	}
	if count != 1 || installed == nil {
		t.Fatalf("archive drop completion contains %d installed records named %q in library %q: %+v", count, archiveName, libraryID, workspace.ModsByLibraryID[libraryID])
	}
	payloadPath := filepath.Join(*installed.InstalledPath, "SPT", "user", "mods", archiveName, "payload.txt")
	contents, err := os.ReadFile(payloadPath)
	if err != nil || string(contents) != "test archive" {
		t.Fatalf("installed archive-drop payload %q = %q, %v", payloadPath, contents, err)
	}
}

func assertArchiveDropProgress(t *testing.T, events []testkit.RecordedEvent, taskID, libraryID string) {
	t.Helper()
	started, completed := false, false
	startedIDs := make(map[string]bool)
	for _, event := range events {
		progress := event.Progress
		if event.Kind != "progress" || progress.LibraryID != libraryID || progress.Operation != models.TaskOperationInstall {
			continue
		}
		if progress.Kind == models.TaskProgressStarted && strings.HasPrefix(progress.TaskID, "drop-") {
			startedIDs[progress.TaskID] = true
		}
		if progress.TaskID != taskID {
			continue
		}
		started = started || progress.Kind == models.TaskProgressStarted
		completed = completed || progress.Kind == models.TaskProgressCompleted && progress.Stage == models.TaskStageTaskCompleted
	}
	if !started || !completed || len(startedIDs) != 1 || !startedIDs[taskID] {
		t.Fatalf("real archive-drop task progress started=%t completed=%t unique drop task IDs=%v; want only %q: events=%+v", started, completed, startedIDs, taskID, events)
	}
}

func waitForTaskHistoryRows(t *testing.T, tester *ui.Tester, titles map[string]string, taskIDs ...string) bool {
	t.Helper()
	viewport := ui.Rect{W: 1200, H: 800}
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		tester.Frame()
		lastErr = validateTaskHistoryAccess(tester.AccessAll(), taskIDs, titles, "Completed", nil, viewport)
		if lastErr == nil {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Logf("Task Center history did not settle: %v", lastErr)
	return false
}

func assertTaskHistoryRows(t *testing.T, tester *ui.Tester, taskIDs []string, titles map[string]string, status string, viewport ui.Rect) {
	t.Helper()
	if err := validateTaskHistoryAccess(tester.AccessAll(), taskIDs, titles, status, nil, viewport); err != nil {
		t.Fatalf("completed task rows are not associated by visible accessibility bounds: %v; nodes=%+v", err, tester.AccessAll())
	}
}

func assertTaskHistoryLogs(t *testing.T, tester *ui.Tester, taskIDs, openIDs []string, titles map[string]string, status string, viewport ui.Rect) {
	t.Helper()
	if err := validateTaskHistoryAccess(tester.AccessAll(), taskIDs, titles, status, openIDs, viewport); err != nil {
		t.Fatalf("task history log disclosure state is not associated with the matching task controls: %v; nodes=%+v", err, tester.AccessAll())
	}
}

func toggleTaskHistoryLog(t *testing.T, tester *ui.Tester, title string, viewport ui.Rect) {
	t.Helper()
	nodes := tester.AccessAll()
	contentViewport, err := taskHistoryScrollViewport(nodes, viewport)
	if err != nil {
		t.Fatalf("Task Center scroll viewport is missing or clipped: %v; nodes=%+v", err, nodes)
	}
	button, err := uniqueTaskHistoryAccessNode(nodes, ui.RoleButton, "Toggle task log "+title)
	if err != nil || !taskHistoryAccessNodeInside(button, viewport) || !taskHistoryAccessNodeInside(button, contentViewport) || button.Disabled {
		t.Fatalf("task %q log toggle is missing, disabled, offscreen, or clipped: node=%+v err=%v viewport=%+v", title, button, err, viewport)
	}
	if err := tester.Click(button.Name); err != nil {
		t.Fatalf("click task %q log control at visible accessibility bounds %+v: %v", title, button.Bounds, err)
	}
	tester.Frame()
}

func validateTaskHistoryAccess(nodes []ui.AccessInfo, taskIDs []string, titles map[string]string, status string, openIDs []string, viewport ui.Rect) error {
	if !taskHistoryValidRect(viewport) || len(taskIDs) == 0 {
		return fmt.Errorf("invalid viewport or empty task identity set: viewport=%+v taskIDs=%v", viewport, taskIDs)
	}
	contentViewport, err := taskHistoryScrollViewport(nodes, viewport)
	if err != nil {
		return err
	}
	controls := make(map[string]ui.AccessInfo, len(taskIDs))
	rows := make(map[string]ui.AccessInfo, len(taskIDs))
	titleCounts := make(map[string]int, len(titles))
	for _, title := range titles {
		titleCounts[title]++
	}
	seenTitlesInOrder := make(map[string]int, len(titles))
	for _, taskID := range taskIDs {
		if taskID == "" {
			return fmt.Errorf("empty task ID in history identity set")
		}
		if _, duplicate := controls[taskID]; duplicate {
			return fmt.Errorf("duplicate task ID %q in history identity set", taskID)
		}
		title := titles[taskID]
		rowName := title
		if titleCounts[title] > 1 {
			// Identical visible titles are numbered by their order in history.
			// The caller supplies those same-title task IDs in expected UI order.
			var matches []ui.AccessInfo
			for _, node := range nodes {
				if node.Role == ui.RoleGroup && strings.HasPrefix(node.Name, title+", entry ") {
					matches = append(matches, node)
				}
			}
			sort.Slice(matches, func(i, j int) bool { return matches[i].Bounds.Y < matches[j].Bounds.Y })
			if len(matches) != titleCounts[title] {
				return fmt.Errorf("history groups for duplicate title %q = %d, want %d", title, len(matches), titleCounts[title])
			}
			rowName = matches[seenTitlesInOrder[title]].Name
			seenTitlesInOrder[title]++
		}
		row, err := uniqueTaskHistoryAccessNode(nodes, ui.RoleGroup, rowName)
		if err != nil {
			return err
		}
		button, err := uniqueTaskHistoryAccessNode(nodes, ui.RoleButton, "Toggle task log "+rowName)
		if err != nil {
			return err
		}
		if !taskHistoryAccessNodeInside(row, viewport) || !taskHistoryAccessNodeInside(row, contentViewport) ||
			button.Disabled || !taskHistoryAccessNodeInside(button, row.Bounds) {
			return fmt.Errorf("task %q row or log control is disabled, offscreen, or clipped: row=%+v control=%+v", taskID, row, button)
		}
		controls[taskID], rows[taskID] = button, row
	}

	open := make(map[string]bool, len(openIDs))
	for _, taskID := range openIDs {
		if _, known := controls[taskID]; !known {
			return fmt.Errorf("open log task ID %q is not among visible tasks %v", taskID, taskIDs)
		}
		if open[taskID] {
			return fmt.Errorf("duplicate open log task ID %q", taskID)
		}
		open[taskID] = true
	}

	var titleNodes []ui.AccessInfo
	seenTitles := make(map[string]bool, len(titles))
	for _, title := range titles {
		if !seenTitles[title] {
			titleNodes = append(titleNodes, taskHistoryNamedNodes(nodes, ui.RoleText, title)...)
			seenTitles[title] = true
		}
	}
	statuses := taskHistoryNamedNodes(nodes, ui.RoleText, status)
	titlesByTask, err := taskHistoryGroupNodes("title", titleNodes, rows, len(taskIDs), viewport, contentViewport)
	if err != nil {
		return err
	}
	statusesByTask, err := taskHistoryGroupNodes("status", statuses, rows, len(taskIDs), viewport, contentViewport)
	if err != nil {
		return err
	}

	logLines := taskHistoryNamedNodes(nodes, ui.RoleGroup, "Operation completed")
	if len(logLines) != len(open) {
		return fmt.Errorf("visible completed log lines=%d, want %d for open task IDs %v", len(logLines), len(open), openIDs)
	}
	logsByTask, err := taskHistoryGroupNodes("log line", logLines, rows, len(open), viewport, contentViewport)
	if err != nil {
		return err
	}
	for taskID, control := range controls {
		titleNode := titlesByTask[taskID]
		if titleNode.Name != titles[taskID] {
			return fmt.Errorf("task %q shows title %q, want %q", taskID, titleNode.Name, titles[taskID])
		}
		statusNode := statusesByTask[taskID]
		if taskHistoryCenterY(titleNode) >= taskHistoryCenterY(statusNode) || taskHistoryCenterY(statusNode) >= taskHistoryCenterY(control) {
			return fmt.Errorf("task %q title, status, and log control do not appear in row order by their visible bounds: title=%+v status=%+v control=%+v", taskID, titleNode, statusNode, control)
		}
		logNode, hasLog := logsByTask[taskID]
		if hasLog != open[taskID] {
			return fmt.Errorf("task %q has visible completed log=%t, want open=%t; log=%+v", taskID, hasLog, open[taskID], logNode)
		}
		if hasLog && taskHistoryCenterY(logNode) <= taskHistoryCenterY(control) {
			return fmt.Errorf("task %q completed log is not below its own visible disclosure control: log=%+v control=%+v", taskID, logNode, control)
		}
	}
	return nil
}

func taskHistoryGroupNodes(label string, candidates []ui.AccessInfo, rows map[string]ui.AccessInfo, want int, viewport, contentViewport ui.Rect) (map[string]ui.AccessInfo, error) {
	if len(candidates) != want {
		return nil, fmt.Errorf("visible %s nodes=%d, want %d: %+v", label, len(candidates), want, candidates)
	}
	owners := make(map[string]ui.AccessInfo, len(candidates))
	for _, candidate := range candidates {
		if !taskHistoryAccessNodeInside(candidate, viewport) || !taskHistoryAccessNodeInside(candidate, contentViewport) {
			return nil, fmt.Errorf("%s is offscreen, clipped, or outside Task Center/window viewport: %+v TaskCenter=%+v window=%+v", label, candidate, contentViewport, viewport)
		}
		var owner string
		for taskID, row := range rows {
			if !taskHistoryAccessNodeInside(candidate, row.Bounds) {
				continue
			}
			if owner != "" {
				return nil, fmt.Errorf("%s lies in overlapping task rows %q and %q: %+v", label, owner, taskID, candidate)
			}
			owner = taskID
		}
		if owner == "" {
			return nil, fmt.Errorf("%s is outside its task row: %+v", label, candidate)
		}
		if _, duplicate := owners[owner]; duplicate {
			return nil, fmt.Errorf("multiple %s nodes in task row %q: %+v", label, owner, candidates)
		}
		owners[owner] = candidate
	}
	return owners, nil
}

func taskHistoryCenterY(node ui.AccessInfo) float64 {
	return float64(node.Bounds.Y + node.Bounds.H/2)
}

func taskHistoryNamedNodes(nodes []ui.AccessInfo, role ui.AccessRole, name string) []ui.AccessInfo {
	var matches []ui.AccessInfo
	for _, node := range nodes {
		if node.Role == role && node.Name == name {
			matches = append(matches, node)
		}
	}
	return matches
}

func taskHistoryScrollViewport(nodes []ui.AccessInfo, windowViewport ui.Rect) (ui.Rect, error) {
	scroll, err := uniqueTaskHistoryAccessNode(nodes, ui.RoleScroll, "Task Center content")
	if err != nil {
		return ui.Rect{}, err
	}
	if !taskHistoryAccessNodeInside(scroll, windowViewport) {
		return ui.Rect{}, fmt.Errorf("Task Center scroll node is offscreen, clipped, or outside the test window: %+v viewport=%+v", scroll, windowViewport)
	}
	return scroll.Bounds, nil
}

func uniqueTaskHistoryAccessNode(nodes []ui.AccessInfo, role ui.AccessRole, name string) (ui.AccessInfo, error) {
	matches := taskHistoryNamedNodes(nodes, role, name)
	if len(matches) != 1 {
		return ui.AccessInfo{}, fmt.Errorf("accessibility node %v %q count=%d; want exactly one", role, name, len(matches))
	}
	return matches[0], nil
}

func taskHistoryAccessNodeInside(node ui.AccessInfo, viewport ui.Rect) bool {
	if node.Offscreen || !taskHistoryValidRect(node.Bounds) || !taskHistoryValidRect(viewport) {
		return false
	}
	return node.Bounds.X >= viewport.X && node.Bounds.Y >= viewport.Y &&
		node.Bounds.X+node.Bounds.W <= viewport.X+viewport.W &&
		node.Bounds.Y+node.Bounds.H <= viewport.Y+viewport.H
}

func taskHistoryValidRect(rect ui.Rect) bool {
	for _, value := range []float32{rect.X, rect.Y, rect.W, rect.H} {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return false
		}
	}
	return rect.W > 0 && rect.H > 0
}

func TestTaskHistoryAccessibilityAssociationPredicates(t *testing.T) {
	viewport := ui.Rect{W: 1200, H: 800}
	ids := []string{"forge-task", "drop-task"}
	titles := map[string]string{ids[0]: "Download · Library: Fixture", ids[1]: "Import · Library: Fixture"}
	base := []ui.AccessInfo{
		{Role: ui.RoleScroll, Name: "Task Center content", Bounds: ui.Rect{X: 40, Y: 80, W: 1120, H: 640}},
		{Role: ui.RoleButton, Name: "Toggle task log " + titles[ids[0]], Bounds: ui.Rect{X: 80, Y: 210, W: 120, H: 18}},
		{Role: ui.RoleButton, Name: "Toggle task log " + titles[ids[1]], Bounds: ui.Rect{X: 80, Y: 360, W: 120, H: 18}},
		{Role: ui.RoleText, Name: titles[ids[0]], Bounds: ui.Rect{X: 80, Y: 150, W: 300, H: 20}},
		{Role: ui.RoleText, Name: "Completed", Bounds: ui.Rect{X: 80, Y: 180, W: 100, H: 18}},
		{Role: ui.RoleText, Name: titles[ids[1]], Bounds: ui.Rect{X: 80, Y: 300, W: 300, H: 20}},
		{Role: ui.RoleText, Name: "Completed", Bounds: ui.Rect{X: 80, Y: 330, W: 100, H: 18}},
		{Role: ui.RoleGroup, Name: titles[ids[0]], Bounds: ui.Rect{X: 64, Y: 140, W: 400, H: 140}},
		{Role: ui.RoleGroup, Name: titles[ids[1]], Bounds: ui.Rect{X: 64, Y: 290, W: 400, H: 140}},
	}
	if err := validateTaskHistoryAccess(base, ids, titles, "Completed", nil, viewport); err != nil {
		t.Fatalf("two closed, visible task rows should pass: %v", err)
	}

	oneOpen := append(append([]ui.AccessInfo(nil), base...), ui.AccessInfo{
		Role: ui.RoleGroup, Name: "Operation completed", Bounds: ui.Rect{X: 80, Y: 234, W: 160, H: 20},
	})
	if err := validateTaskHistoryAccess(oneOpen, ids, titles, "Completed", []string{ids[0]}, viewport); err != nil {
		t.Fatalf("one visible log should belong to only its open task row: %v", err)
	}
	twoOpen := append(append([]ui.AccessInfo(nil), oneOpen...), ui.AccessInfo{
		Role: ui.RoleGroup, Name: "Operation completed", Bounds: ui.Rect{X: 80, Y: 384, W: 160, H: 20},
	})
	if err := validateTaskHistoryAccess(twoOpen, ids, titles, "Completed", ids, viewport); err != nil {
		t.Fatalf("both visible logs should map to their own rows: %v", err)
	}

	sameTitle := append([]ui.AccessInfo(nil), twoOpen...)
	sameTitle[5].Name = sameTitle[3].Name
	sameTitle[7].Name = sameTitle[3].Name + ", entry 1"
	sameTitle[8].Name = sameTitle[3].Name + ", entry 2"
	sameTitle[1].Name = "Toggle task log " + sameTitle[7].Name
	sameTitle[2].Name = "Toggle task log " + sameTitle[8].Name
	if err := validateTaskHistoryAccess(sameTitle, ids, map[string]string{ids[0]: sameTitle[3].Name, ids[1]: sameTitle[3].Name}, "Completed", ids, viewport); err != nil {
		t.Fatalf("two identical titles should keep their own history groups and controls: %v", err)
	}

	misassociated := append([]ui.AccessInfo(nil), base...)
	misassociated[4].Bounds.Y = 335 // Move the Forge status into the drop row.
	if err := validateTaskHistoryAccess(misassociated, ids, titles, "Completed", nil, viewport); err == nil {
		t.Fatal("two status nodes assigned to one task row should be rejected")
	}
	clipped := append([]ui.AccessInfo(nil), base...)
	clipped[1].Bounds.X = 1150 // Cross the scroll's right edge without changing Y.
	clipped[1].Bounds.W = 20
	if err := validateTaskHistoryAccess(clipped, ids, titles, "Completed", nil, viewport); err == nil {
		t.Fatal("a horizontally clipped task log control should be rejected")
	}
	offscreen := append([]ui.AccessInfo(nil), base...)
	offscreen[3].Offscreen = true
	if err := validateTaskHistoryAccess(offscreen, ids, titles, "Completed", nil, viewport); err == nil {
		t.Fatal("an offscreen task title should be rejected")
	}
	duplicateNode := append(append([]ui.AccessInfo(nil), base...), base[1])
	if err := validateTaskHistoryAccess(duplicateNode, ids, titles, "Completed", nil, viewport); err == nil {
		t.Fatal("a duplicate task log accessibility node should be rejected")
	}
	duplicateID := []string{ids[0], ids[0]}
	if err := validateTaskHistoryAccess(base, duplicateID, titles, "Completed", nil, viewport); err == nil {
		t.Fatal("a duplicate task ID should be rejected")
	}
}

func assertWorkspaceMatchesTaskReceipt(t *testing.T, event models.WorkspaceEvent, state *uiapp.SessionState) {
	t.Helper()
	for _, attempt := range state.TaskAttempts() {
		if attempt.TaskID == event.TaskID && attempt.LibraryID == event.LibraryID && attempt.ReceiptAdopted {
			if event.ClientAttemptID == attempt.ClientAttemptID && event.ExecutionID == attempt.ExecutionID {
				return
			}
		}
	}
	t.Fatalf("workspace completion did not carry the accepted receipt: task %q library %q", event.TaskID, event.LibraryID)
}
