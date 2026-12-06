### Codebase Overview
- **Language**: Go (MyGo app), JavaScript (browser tests and tooling)
- **Build**: Go for the app
- **Browser test runtime**: Bun
- **Project**: Game mod management and development

### Development shell
- With Nix, `nix develop -c ...` is also valid.
- Run browser-test package commands with `bun run --cwd e2e/browser ...`.
- For browser E2E on WSL, when `/dev/dxg` and the WSL GPU driver mounts are available, use `nix develop .#e2e-wsl-gpu -c xvfb-run -a ...`. Check GPU access with `bun scripts/check-wsl-gpu.mjs` inside that profile. Otherwise, use the normal `e2e` profile.
- For agent-driven Linux native desktop GUI verification, use `nix develop .#e2e` and run `task dev` to start the Wails desktop app. When no usable display is available, run the app and the agent's GUI interactions on the same Xvfb display; `xvfb-run -a` can manage the display for a single command or shell. The `e2e` profile provides `xdpyinfo`, `xdotool`, and ImageMagick `import` for display checks, input, and screenshots. See `.agents/skills/e2e/references/driving.md` for display readiness and cleanup. Verify the app has painted before assessing screenshots. Browser E2E and `test:agent` do not verify native window behavior.

### Development Guidelines
- **Testing**: Add tests for new features, refactor existing tests after changes
- **Code Duplication**: Check for existing logic before adding new code, prefer extraction
- **Gates**: `.github/workflows/test.yml` is the source of truth for automatic CI gates. Browser E2E journeys and browser-only WASM contract proofs are optional checks; their scripts and task commands remain available for manual use. Web/WASM build outputs remain part of CI. The headless real-service Sync journeys and native-window Linux/Xvfb journey are automatic Linux CI gates; native diagnostics upload even when the journey fails.

### Local gates and CI
- Local changes run only the gates the change touches: `gofmt` for Go files plus focused tests for the packages you changed. Use the browser-test scripts defined in `e2e/browser/package.json` for browser code. Do not run the full suite locally.
- Push the branch to run the full suite. `.github/workflows/test.yml` triggers on every branch push and on pull requests into `main`; CI is the source of truth for full tests.
- CI runs one job, `linux`. It checks Go formatting, vet, Go tests, the headless real-service Sync journeys, server-tagged backend tests, the eligible Linux policy save/reopen journey, and the native-window Xvfb journey. It builds web, desktop, server, server-E2E, and WASM artifacts, then smoke-tests server HTTP and static-site responses. Chromium/browser journeys and browser-only WASM proofs are not automatic CI gates.
- CI builds both artifacts from one source: `modkeeper` (desktop) and `modkeeper-server` (headless, `-tags server`). Server mode is a build tag, not a runtime switch, so one binary cannot serve both roles. CI stores build outputs in `build/ci/` for the job.
- Keep a green CI run as the merge condition. A local pass is not evidence for gates you did not run.

### Work isolation
- Use one branch per task and one worktree per branch: `git worktree add ../modkeeper-<task> -b <task>`.
- Prefer Git worktrees over `jj workspace add`. A jj workspace only works here with `--colocate`: without a Git working tree Nix cannot evaluate the flake, because it reads repository state through Git.
- Do not mix unrelated work in one branch or commit. Commit on the branch and let CI run before merging.

### Browser test specifics
- Bun provides the browser-test package runtime.
- Install browser-test dependencies with `bun install --cwd e2e/browser --frozen-lockfile --ignore-scripts`.
- Use Chromium with its sandbox enabled. Do not add `--no-sandbox` to bypass local sandbox restrictions.

<!-- Problem Decomposition Specification -->
Identify the underlying core critical question that remains unstated, and articulate it clearly.
When decomposing problems, prioritize clarifying causal mechanisms instead of building excessive hierarchical structures. Do not stack empty abstract layers merely to feign profound analysis.
<!-- Problem Decomposition Specification -->
