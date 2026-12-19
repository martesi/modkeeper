### Codebase Overview
- **Language**: Go (MyGo app), TypeScript (Windows build tooling)
- **Build**: Go for the app
- **Project**: Game mod management and development

### Development shell
- With Nix, `nix develop -c ...` is also valid.
- For agent-driven Linux native desktop GUI verification, use `nix develop .#e2e` and run `task run` to start the MyGo desktop app. When no usable display is available, run the app and the agent's GUI interactions on the same Xvfb display; `xvfb-run -a` can manage the display for a single command or shell. The `e2e` profile provides `xdpyinfo`, `xdotool`, and ImageMagick `import` for display checks, input, and screenshots. See `.agents/skills/e2e/references/driving.md` for display readiness and cleanup. Verify the app has painted before assessing screenshots. Headless Go journeys do not verify native window behavior.

### Development Guidelines
- **Testing**: Add tests for new features, refactor existing tests after changes
- **Code Duplication**: Check for existing logic before adding new code, prefer extraction
- **Gates**: `.github/workflows/test.yml` is the source of truth for automatic CI gates. CI runs the built Chromium shell journey. Broader browser journeys and browser-only WASM contract proofs remain manual. Web/WASM build outputs remain part of CI. The headless real-service Sync journeys and native-window Linux/Xvfb journey are automatic Linux CI gates; native diagnostics upload even when the journey fails.

### UI localization
- Keep app-owned labels, accessible names, errors, and complete messages in `uiapp/locales/en.json`.
- Use MyGo's generated typed calls. Keep paths, dataset text, diagnostic logs, trace keys, and persisted values separate.
- For a UI change, regenerate with `task i18n:generate`; commit the catalog and generated Go together.
- The Manage Library locale test switches the real view to MyGo's en-XA pseudo-locale and verifies saved enum values.

### Local gates and CI
- Local changes run only the gates the change touches: `gofmt` for Go files plus focused tests for the packages you changed. Do not run the full suite locally.
- Push the branch to run the full suite. `.github/workflows/test.yml` triggers on every branch push and on pull requests into `main`; CI is the source of truth for full tests.
- Native diagnostics upload even when the Linux window journey fails.
- Keep a green CI run as the merge condition. A local pass is not evidence for gates you did not run.

### Work isolation
- Prefer Git worktrees over `jj workspace add`. A jj workspace only works here with `--colocate`: without a Git working tree Nix cannot evaluate the flake, because it reads repository state through Git.
- Do not mix unrelated work in one branch or commit. Commit on the branch and let CI run before merging.

<!-- Problem Decomposition Specification -->
Identify the underlying core critical question that remains unstated, and articulate it clearly.
When decomposing problems, prioritize clarifying causal mechanisms instead of building excessive hierarchical structures. Do not stack empty abstract layers merely to feign profound analysis.
<!-- Problem Decomposition Specification -->
