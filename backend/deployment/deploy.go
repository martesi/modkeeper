package deployment

import (
	"context"
	"errors"
	"fmt"
	"github.com/martes/modkeeper/backend/linker"
	"github.com/martes/modkeeper/backend/models"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

type Reporter interface {
	Progress(models.TaskProgressStage, *float64)
}

// ModFailure is kept local until the foundation's shared error records land.
type ModFailure struct {
	ModID        string `json:"modId"`
	RelativePath string
	Error        *models.Error `json:"error"`
}
type Report struct {
	Failures []ModFailure
	Deployed int
}

func ensureAbsentTarget(target, label string) error {
	_, err := os.Lstat(target)
	if err == nil {
		return collision(label)
	}
	if os.IsNotExist(err) {
		if isLink(target) {
			return collision(label)
		}
		return nil
	}
	return ioError(err)
}

func preflightState(l Layout, plan DeploymentPlan, state DeploymentState) ([]DeploymentArtifact, error) {
	for _, d := range state.CreatedDirs {
		if !contained(l.GameRoot, d, true) {
			return nil, collision(d)
		}
	}
	desired := make(map[string]DeploymentArtifact, len(plan.Artifacts))
	for _, want := range plan.Artifacts {
		desired[pathKey(want.Target)] = want
	}
	recordedTargets := make(map[string]DeploymentArtifact, len(state.Artifacts))
	var remove []DeploymentArtifact
	for _, a := range state.Artifacts {
		recordedTargets[pathKey(a.Target)] = a
		if !contained(l.GameRoot, a.Target, false) {
			return nil, collision(a.Target)
		}
		if want, ok := desired[pathKey(a.Target)]; ok && equal(a, want) {
			keep, err := current(l, a)
			if err != nil {
				return nil, ioError(err)
			}
			if keep {
				continue
			}
		}
		_, e := os.Lstat(filepath.Join(l.GameRoot, a.Target))
		if os.IsNotExist(e) {
			if isLink(filepath.Join(l.GameRoot, a.Target)) {
				return nil, collision(a.Target)
			}
			continue
		}
		if e != nil {
			return nil, ioError(e)
		}
		ok, e := recorded(l, a)
		if e != nil {
			return nil, ioError(e)
		}
		if !ok {
			return nil, collision(a.Target)
		}
		remove = append(remove, a)
	}
	for i := range plan.Artifacts {
		a := plan.Artifacts[i]
		if !contained(l.GameRoot, a.Target, false) {
			return nil, collision(a.Target)
		}
		if _, ok := sourcePath(l, a.Source, true); !ok {
			return nil, collision(a.Source)
		}
		_, err := os.Lstat(filepath.Join(l.GameRoot, a.Target))
		if err == nil {
			owned := false
			if old, exists := recordedTargets[pathKey(a.Target)]; exists {
				var e error
				owned, e = recorded(l, old)
				if e != nil {
					return nil, ioError(e)
				}
			}
			if !owned {
				owned, err = replaceableCreatedDirectory(l, a.Target, state, remove)
				if err != nil {
					return nil, ioError(err)
				}
			}
			if !owned {
				return nil, collision(a.Target)
			}
		} else if os.IsNotExist(err) && isLink(filepath.Join(l.GameRoot, a.Target)) {
			return nil, collision(a.Target)
		} else if !os.IsNotExist(err) {
			return nil, ioError(err)
		}
	}
	for _, d := range plan.Directories {
		if !contained(l.GameRoot, d, true) {
			return nil, collision(d)
		}
	}
	return remove, nil
}

// A copy deployment records directories it created. When a later policy uses
// directory links, replace such a directory only if every entry in its tree
// is also tracked and scheduled for removal. This preserves untracked files.
func replaceableCreatedDirectory(l Layout, target string, state DeploymentState, remove []DeploymentArtifact) (bool, error) {
	createdDirs := make(map[string]bool, len(state.CreatedDirs))
	for _, dir := range state.CreatedDirs {
		createdDirs[pathKey(dir)] = true
	}
	if !createdDirs[pathKey(target)] {
		return false, nil
	}
	removedArtifacts := make(map[string]bool, len(remove))
	for _, artifact := range remove {
		removedArtifacts[pathKey(artifact.Target)] = true
	}

	var inspect func(string) (bool, error)
	inspect = func(dir string) (bool, error) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return false, err
		}
		for _, entry := range entries {
			child := filepath.Join(dir, entry.Name())
			rel, err := filepath.Rel(l.GameRoot, child)
			if err != nil {
				return false, err
			}
			key := pathKey(rel)
			info, err := os.Lstat(child)
			if err != nil {
				return false, err
			}
			if info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
				if !createdDirs[key] {
					return false, nil
				}
				ok, err := inspect(child)
				if err != nil || !ok {
					return ok, err
				}
				continue
			}
			if !removedArtifacts[key] {
				return false, nil
			}
		}
		return true, nil
	}

	return inspect(filepath.Join(l.GameRoot, target))
}

func Preflight(l Layout, plan DeploymentPlan) error {
	if err := CheckNoPendingSync(l); err != nil {
		return err
	}
	state, e := LoadState(l)
	if e != nil {
		return e
	}
	return preflight(l, plan, state)
}

func preflight(l Layout, plan DeploymentPlan, state DeploymentState) error {
	if _, err := preflightState(l, plan, state); err != nil {
		return err
	}
	_, err := planPurge(l)
	return err
}
func Deploy(l Layout, plan DeploymentPlan) error {
	release, err := acquireMutationLock(l)
	if err != nil {
		return ioError(fmt.Errorf("lock deployment mutations: %w", err))
	}
	defer release()
	if err := CheckNoPendingSync(l); err != nil {
		return err
	}
	state, err := LoadState(l)
	if err != nil {
		return err
	}
	if _, err := preflightState(l, plan, state); err != nil {
		return err
	}
	purgeLinks, err := planPurge(l)
	if err != nil {
		return err
	}
	intentToken, err := saveSyncIntent(l, plan, state, purgeLinks)
	if err != nil {
		return err
	}
	if err := deployWithBoundary(l, plan, nil, nil, nil, intentToken); err != nil {
		return err
	}
	return clearSyncIntent(l, intentToken)
}

func deployWithBoundary(l Layout, plan DeploymentPlan, beforePersist, afterPublication, afterStateSave func() error, syncToken string) error {
	return deployWithBoundaryAndStateWriter(l, plan, beforePersist, afterPublication, afterStateSave, syncToken, writeDeploymentState, nil)
}

// linkDelta retains only artifacts Sync may mutate in its preflight and journal.
func linkDelta(plan DeploymentPlan, state DeploymentState) (DeploymentPlan, DeploymentState, map[string]DeploymentArtifact) {
	kept := map[string]DeploymentArtifact{}
	if plan.Method != models.DeploymentMethodLink {
		return plan, state, kept
	}
	old := make(map[string]DeploymentArtifact, len(state.Artifacts))
	for _, a := range state.Artifacts {
		old[pathKey(a.Target)] = a
	}
	changes := plan
	changes.Artifacts = make([]DeploymentArtifact, 0, len(plan.Artifacts))
	for _, a := range plan.Artifacts {
		key := pathKey(a.Target)
		if previous, ok := old[key]; ok && equal(previous, a) {
			// A carried hardlink record preserves its FileID. A freshly
			// planned hardlink may have identical bytes but a new source.
			if a.Kind == linker.Symlink || a.Kind == linker.Hardlink && a.FileID != "" && a.FileID == previous.FileID {
				kept[key] = previous
				continue
			}
		}
		changes.Artifacts = append(changes.Artifacts, a)
	}
	previous := state
	previous.Artifacts = make([]DeploymentArtifact, 0, len(state.Artifacts)-len(kept))
	for _, a := range state.Artifacts {
		if _, keep := kept[pathKey(a.Target)]; !keep {
			previous.Artifacts = append(previous.Artifacts, a)
		}
	}
	needed := map[string]bool{}
	for _, a := range changes.Artifacts {
		for _, dir := range ancestors(filepath.Dir(a.Target)) {
			needed[dir] = true
		}
	}
	wanted := make(map[string]bool, len(plan.Directories))
	changes.Directories = nil
	for _, dir := range plan.Directories {
		key := pathKey(dir)
		wanted[key] = true
		if needed[key] {
			changes.Directories = append(changes.Directories, dir)
		}
	}
	previous.CreatedDirs = nil
	for _, dir := range state.CreatedDirs {
		if !wanted[pathKey(dir)] {
			previous.CreatedDirs = append(previous.CreatedDirs, dir)
		}
	}
	return changes, previous, kept
}

func deployWithBoundaryAndStateWriter(l Layout, plan DeploymentPlan, beforePersist, afterPublication, afterStateSave func() error, syncToken string, stateWriter func(Layout, DeploymentState) error, duringStaging func() error) error {
	state, e := LoadState(l)
	if e != nil {
		return e
	}
	changes, previous, kept := linkDelta(plan, state)
	// Recheck the intended mutations immediately before touching the game tree.
	remove, e := preflightState(l, changes, previous)
	if e != nil {
		return e
	}
	mutatedDirs := map[string]bool{}
	for _, a := range remove {
		if !contained(l.GameRoot, a.Target, false) {
			return collision(a.Target)
		}
		ok, e := recorded(l, a)
		if e != nil {
			return ioError(e)
		}
		if !ok {
			return collision(a.Target)
		}
		if e = os.Remove(filepath.Join(l.GameRoot, a.Target)); e != nil {
			return ioError(e)
		}
		mutatedDirs[filepath.Dir(filepath.Join(l.GameRoot, a.Target))] = true
		forgetLiveArtifact(l, a.Target)
	}
	created := map[string]bool{}
	// Persisted paths are not proof that a directory is still ours. Remove an
	// empty directory only while its process-local object pin still matches.
	desiredDirs := map[string]bool{}
	for _, dir := range plan.Directories {
		desiredDirs[pathKey(dir)] = true
	}
	for _, dir := range state.CreatedDirs {
		if desiredDirs[pathKey(dir)] {
			created[pathKey(dir)] = true
			continue
		}
		removed, err := removePinnedDirectory(l, dir)
		if err != nil {
			return ioError(fmt.Errorf("remove owned deployment directory %q: %w", dir, err))
		}
		if removed {
			mutatedDirs[filepath.Dir(filepath.Join(l.GameRoot, dir))] = true
		}
	}
	for _, d := range changes.Directories {
		if !contained(l.GameRoot, d, true) {
			return collision(d)
		}
		p := filepath.Join(l.GameRoot, d)
		_, e := os.Lstat(p)
		if os.IsNotExist(e) {
			if e = os.Mkdir(p, 0755); e != nil {
				return ioError(e)
			}
			if e = pinCreatedDirectory(l, d); e != nil {
				return ioError(fmt.Errorf("pin created deployment directory %q: %w", d, e))
			}
			mutatedDirs[filepath.Dir(p)] = true
			if !IsProtected(d, l.Rules) {
				created[d] = true
			}
		} else if e != nil {
			return ioError(e)
		}
	}
	for i := range plan.Artifacts {
		a := plan.Artifacts[i]
		if old, keep := kept[pathKey(a.Target)]; keep {
			plan.Artifacts[i] = old
			continue
		}
		target := filepath.Join(l.GameRoot, a.Target)
		if !contained(l.GameRoot, a.Target, false) {
			return collision(a.Target)
		}
		if e := ensureAbsentTarget(target, a.Target); e != nil {
			keep := false
			for _, old := range state.Artifacts {
				if equal(old, a) {
					ok, err := current(l, old)
					if err != nil {
						return ioError(err)
					}
					keep = ok
					if keep {
						plan.Artifacts[i] = old
					}
				}
			}
			if keep {
				continue
			}
			return e
		}
		source, ok := sourcePath(l, a.Source, true)
		if !ok {
			return collision(a.Source)
		}
		stage := ""
		if a.Kind == linker.Copy {
			stage = filepath.Join(l.GameRoot, stagePathForTarget(l.GameRoot, a.Target, syncToken))
		}
		switch a.Kind {
		case linker.Copy, linker.Hardlink:
			e = linker.CreateWithPublicationBoundary(source, target, a.Kind, stage, captureLiveArtifact(l, a.Target), duringStaging)
		case linker.Symlink, linker.Junction:
			e = linker.Create(source, target, a.Kind)
			if e == nil {
				_, e = captureLivePathArtifact(l, a.Target)(target)
			}
		default:
			e = invalid(l, "artifact kind has no safe publication method")
		}
		if e != nil {
			return ioError(e)
		}
		if a.Kind == linker.Copy {
			fingerprint, fingerprintErr := liveObjectFingerprint(l, a.Target)
			if fingerprintErr != nil {
				return ioError(fingerprintErr)
			}
			if a.Fingerprint != nil && fingerprint != *a.Fingerprint {
				return collision(a.Target)
			}
			a.Fingerprint = &fingerprint
		}
		plan.Artifacts[i] = a
		mutatedDirs[filepath.Dir(target)] = true
		if afterPublication != nil {
			if err := afterPublication(); err != nil {
				return err
			}
		}
	}
	for _, dir := range sortedKeys(mutatedDirs) {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			dir = filepath.Dir(dir)
		} else if err != nil {
			return ioError(fmt.Errorf("inspect game directory after deployment mutation %q: %w", dir, err))
		}
		if err := syncDirectoryDurably(dir); err != nil {
			return ioError(fmt.Errorf("sync game directory after deployment mutation %q: %w", dir, err))
		}
	}
	if beforePersist != nil {
		if e := beforePersist(); e != nil {
			return e
		}
	}
	newState := DeploymentState{Artifacts: plan.Artifacts, CreatedDirs: sortedKeys(created), Method: plan.Method, TargetRuntime: plan.TargetRuntime}
	newState.SyncToken = syncToken
	stateContent := DeploymentState{Artifacts: state.Artifacts, CreatedDirs: state.CreatedDirs, Method: state.Method, TargetRuntime: state.TargetRuntime}
	newStateContent := DeploymentState{Artifacts: newState.Artifacts, CreatedDirs: newState.CreatedDirs, Method: newState.Method, TargetRuntime: newState.TargetRuntime}
	if reflect.DeepEqual(stateContent, newStateContent) {
		newState.SyncToken = state.SyncToken
		newState.Receipt = state.Receipt
		newState.FileID = state.FileID
	}
	if !reflect.DeepEqual(state, newState) {
		if err := stateWriter(l, newState); err != nil {
			return err
		}
	}
	if afterStateSave != nil {
		return afterStateSave()
	}
	return nil
}

func DeployStale(l Layout, mods []models.Mod) (bool, error) {
	state, e := LoadState(l)
	if e != nil {
		return false, e
	}
	for _, a := range state.Artifacts {
		ok, e := current(l, a)
		if e != nil {
			return false, ioError(e)
		}
		if !ok {
			return true, nil
		}
	}
	plan, e := Plan(mods, l)
	if e != nil {
		return true, e
	}
	if len(plan.Artifacts) != len(state.Artifacts) {
		return true, nil
	}
	for i, a := range plan.Artifacts {
		if !equal(a, state.Artifacts[i]) {
			return true, nil
		}
	}
	return false, nil
}
func Sync(ctx context.Context, l Layout, mods []models.Mod, progress Reporter) (Report, error) {
	return SyncWithMethod(ctx, l, mods, models.DeploymentMethodCopyFirst, progress)
}

func SyncWithMethod(ctx context.Context, l Layout, mods []models.Mod, method models.DeploymentMethod, progress Reporter) (Report, error) {
	target := models.TargetWindows
	if method != models.DeploymentMethodCopyFirst {
		target = models.TargetLinux
	}
	return SyncWithPolicy(ctx, l, mods, models.DeploymentPolicy{TargetRuntime: target, DeploymentMethod: method}, progress)
}

func SyncWithPolicy(ctx context.Context, l Layout, mods []models.Mod, policy models.DeploymentPolicy, progress Reporter) (Report, error) {
	return syncWithPolicyAndHooks(ctx, l, mods, policy, progress, probeLinkConsumer, nil, e2eSyncBoundary(ctx), writeDeploymentState)
}

func syncWithPolicy(ctx context.Context, l Layout, mods []models.Mod, policy models.DeploymentPolicy, progress Reporter, probeLink func(Layout) (linker.Capabilities, error)) (Report, error) {
	return syncWithPolicyAndHooks(ctx, l, mods, policy, progress, probeLink, nil, nil, writeDeploymentState)
}

func syncWithBoundary(ctx context.Context, l Layout, mods []models.Mod, progress Reporter, beforeTargetCheck func(string) error) (Report, error) {
	return syncWithHooks(ctx, l, mods, progress, beforeTargetCheck, nil)
}

func syncWithHooks(ctx context.Context, l Layout, mods []models.Mod, progress Reporter, beforeTargetCheck func(string) error, boundary func(string) error) (Report, error) {
	return syncWithHooksAndStateWriter(ctx, l, mods, progress, beforeTargetCheck, boundary, writeDeploymentState)
}

func syncWithHooksAndStateWriter(ctx context.Context, l Layout, mods []models.Mod, progress Reporter, beforeTargetCheck func(string) error, boundary func(string) error, stateWriter func(Layout, DeploymentState) error) (Report, error) {
	return syncWithPolicyAndHooks(ctx, l, mods, models.DeploymentPolicy{
		TargetRuntime: models.TargetWindows, DeploymentMethod: models.DeploymentMethodCopyFirst,
	}, progress, probeLinkConsumer, beforeTargetCheck, boundary, stateWriter)
}

func syncWithPolicyAndHooks(ctx context.Context, l Layout, mods []models.Mod, policy models.DeploymentPolicy, progress Reporter, probeLink func(Layout) (linker.Capabilities, error), beforeTargetCheck func(string) error, boundary func(string) error, stateWriter func(Layout, DeploymentState) error) (Report, error) {
	release, err := acquireMutationLock(l)
	if err != nil {
		return Report{}, ioError(fmt.Errorf("lock sync mutations: %w", err))
	}
	defer release()
	stage := func(s models.TaskProgressStage) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if progress != nil {
			progress.Progress(s, nil)
		}
		return nil
	}
	if e := recoverSyncIntent(l); e != nil {
		return Report{}, e
	}
	if e := stage(models.TaskStageSyncPlan); e != nil {
		return Report{}, e
	}
	if !policy.Valid() {
		return Report{}, models.Fail(models.ParseError, "invalid deployment policy")
	}
	if err := checkPurgeRecovery(l); err != nil {
		return Report{}, err
	}
	state, e := LoadState(l)
	if e != nil {
		return Report{}, e
	}
	file, dir, e := deploymentKinds(l, policy.DeploymentMethod, probeLink)
	if e != nil {
		return Report{}, e
	}
	index := indexDeployment(state)
	planFor := func(candidate []models.Mod) (DeploymentPlan, error) {
		plan, err := planWithRecordedState(candidate, l, file, dir, policy.TargetRuntime, index, policy.DeploymentMethod == models.DeploymentMethodLink)
		plan.Method = policy.DeploymentMethod
		plan.TargetRuntime = policy.TargetRuntime
		return plan, err
	}
	enabled := make([]models.Mod, 0, len(mods))
	for _, mod := range mods {
		if mod.Enabled {
			enabled = append(enabled, mod)
		}
	}
	claims, owners, files, e := discoverClaims(enabled, l)
	if e != nil {
		return Report{}, e
	}
	conflicted, unattributed := claimConflicts(claims, policy.TargetRuntime)
	if unattributed != "" {
		return Report{}, collision(unattributed)
	}
	failuresByID := map[string]ModFailure{}
	for id, target := range conflicted {
		failuresByID[id] = ModFailure{ModID: id, Error: codedCollision(target), RelativePath: target}
	}
	collectFailures := func() []ModFailure {
		failures := make([]ModFailure, 0, len(failuresByID))
		for _, id := range sortedKeys(failuresByID) {
			failures = append(failures, failuresByID[id])
		}
		return failures
	}
	recordCollision := func(id string, err error, coded *models.Error) {
		failure := ModFailure{ModID: id, Error: coded}
		var conflict *collisionError
		if errors.As(err, &conflict) {
			failure.RelativePath = conflict.path
		}
		failuresByID[id] = failure
	}
	deployable := make([]models.Mod, 0, len(enabled))
	for _, mod := range enabled {
		if _, excluded := conflicted[mod.ID]; !excluded {
			deployable = append(deployable, mod)
		}
	}
	var plan DeploymentPlan
	var planErr error
	if len(conflicted) == 0 {
		plan, planErr = planFromClaims(l, file, dir, index, owners, files, policy.DeploymentMethod == models.DeploymentMethodLink)
		plan.Method = policy.DeploymentMethod
		plan.TargetRuntime = policy.TargetRuntime
	} else {
		plan, planErr = planFor(deployable)
	}
	if planErr != nil {
		var coded *models.Error
		if !errors.As(planErr, &coded) || coded.Code != models.FileCollision {
			return Report{Failures: collectFailures()}, planErr
		}
		if len(deployable) < 2 {
			if len(deployable) == 1 {
				recordCollision(deployable[0].ID, planErr, coded)
			}
			return Report{Failures: collectFailures()}, planErr
		}
		// Only actual target collisions need per-mod attribution. Inspect each
		// candidate plan, not the entire prior deployment and purge roots.
		remaining := make([]models.Mod, 0, len(deployable))
		for _, mod := range deployable {
			if err := ctx.Err(); err != nil {
				return Report{}, err
			}
			_, err := planFor([]models.Mod{mod})
			if err == nil {
				remaining = append(remaining, mod)
				continue
			}
			var modErr *models.Error
			if !errors.As(err, &modErr) || modErr.Code != models.FileCollision {
				return Report{}, err
			}
			recordCollision(mod.ID, err, modErr)
		}
		if len(remaining) == len(deployable) {
			return Report{}, planErr
		}
		deployable = remaining
		plan, planErr = planFor(deployable)
		if planErr != nil {
			return Report{}, planErr
		}
	}
	failures := collectFailures()
	if len(deployable) == 0 && len(failures) > 0 {
		return Report{Failures: failures}, failures[0].Error
	}
	if len(failures) > 0 {
		if e := guardExcludedArtifacts(state, failures); e != nil {
			return Report{Failures: failures}, e
		}
	}
	if e = stage(models.TaskStageSyncPreflight); e != nil {
		return Report{}, e
	}
	changes, previous, _ := linkDelta(plan, state)
	if plan.Method == models.DeploymentMethodLink && len(plan.Artifacts) > 0 &&
		len(changes.Artifacts) == 0 && len(previous.Artifacts) == 0 && len(previous.CreatedDirs) == 0 && plan.Method == state.Method && plan.TargetRuntime == state.TargetRuntime {
		if e = stage(models.TaskStageSyncPersist); e != nil {
			return Report{}, e
		}
		return Report{Failures: failures, Deployed: len(plan.Artifacts)}, nil
	}
	if _, e = preflightState(l, changes, previous); e != nil {
		return Report{}, e
	}
	if beforeTargetCheck != nil && len(changes.Artifacts) > 0 {
		if e = beforeTargetCheck(filepath.Join(l.GameRoot, changes.Artifacts[0].Target)); e != nil {
			return Report{}, e
		}
		if _, e = preflightState(l, changes, previous); e != nil {
			return Report{}, e
		}
	}
	empty := len(plan.Artifacts) == 0 && len(plan.Directories) == 0 && len(state.Artifacts) == 0 && len(state.CreatedDirs) == 0
	if empty && hasCompletedUnpinnedSyncJournal(l) {
		if e = stage(models.TaskStageSyncCleanup); e != nil {
			return Report{}, e
		}
		if e = stage(models.TaskStageSyncPersist); e != nil {
			return Report{}, e
		}
		return Report{Failures: failures}, nil
	}
	intentToken, intentErr := saveSyncIntent(l, changes, previous, nil)
	if intentErr != nil {
		return Report{}, intentErr
	}
	if boundary != nil {
		if e = boundary("intent-persisted"); e != nil {
			return Report{}, e
		}
	}
	if e = stage(models.TaskStageSyncCleanup); e != nil {
		return Report{}, e
	}
	if empty {
		if _, err := os.Lstat(l.Paths().Deployment); os.IsNotExist(err) {
			if e = clearSyncIntent(l, intentToken); e != nil {
				return Report{}, e
			}
			if e = stage(models.TaskStageSyncPersist); e != nil {
				return Report{}, e
			}
			return Report{Failures: failures}, nil
		} else if err != nil {
			return Report{}, ioError(err)
		}
	}
	if e = stage(models.TaskStageSyncDeploy); e != nil {
		return Report{}, e
	}
	if boundary != nil {
		if e = boundary("pre-publication"); e != nil {
			return Report{}, e
		}
	}
	if e = deployWithBoundaryAndStateWriter(l, plan, func() error {
		if boundary != nil {
			if err := boundary("pre-state-save"); err != nil {
				return err
			}
		}
		return stage(models.TaskStageSyncPersist)
	}, func() error {
		if boundary != nil {
			return boundary("post-publication")
		}
		return nil
	}, func() error {
		if boundary != nil {
			return boundary("state-saved")
		}
		return nil
	}, intentToken, stateWriter, func() error {
		if boundary != nil {
			return boundary("during-staging")
		}
		return nil
	}); e != nil {
		return Report{}, e
	}
	if e = clearSyncIntent(l, intentToken); e != nil {
		return Report{}, e
	}
	return Report{Failures: failures, Deployed: len(plan.Artifacts)}, nil
}

func codedCollision(path string) *models.Error {
	var coded *models.Error
	_ = errors.As(collision(path), &coded)
	return coded
}

func guardExcludedArtifacts(state DeploymentState, failures []ModFailure) error {
	excluded := make(map[string]bool, len(failures))
	for _, failure := range failures {
		excluded[failure.ModID] = true
	}
	belongsToExcluded := func(rel string) bool {
		parts := strings.Split(filepath.ToSlash(rel), "/")
		return len(parts) > 1 && parts[0] == "mods" && excluded[parts[1]]
	}
	for _, artifact := range state.Artifacts {
		if belongsToExcluded(artifact.Source) {
			return collision(artifact.Target)
		}
	}
	return nil
}
