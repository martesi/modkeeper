# Native UI screenshot review

The **UI screenshots** pull request workflow renders six light-mode scenes at 1200 × 800: Library toolbar,
Sync → Purge, Add Mod → Add folder, the active Manage Library footer, Remove confirmation, and the New Library picker.
Both revisions use the same MyGo Tester, pinned fonts, real backend, and disposable fixture with fixed paths.
The test drives the real menus and dialogs; picker callbacks are stubbed to avoid OS dialogs. If base predates Purge,
its closed toolbar is labeled as the before state. An expected candidate control that is missing fails capture.

The workflow compares decoded pixels. Idle Library covers the whole window; interaction scenes compare the relevant
controls or dialog so background changes do not repeat in every review. Changed scenes get a close-up with before,
after, and pink diff panels (left to right or top to bottom), plus an archive of their full frames. GitHub hosts downloads for 14 days. This is a
review aid, separate from the test gate.

## Activation and trust

The **UI screenshot comment** workflow starts after its workflow and script land on the default branch. Before that, open the capture workflow run for its artifacts. After activation, a new comparison on a same-repository pull request creates or updates one GitHub Actions comment. Fork pull requests retain artifacts on their runs.

The capture workflow uses a read-only token and no repository secrets. The comment workflow loads default-branch code and reads GitHub run, pull request and artifact metadata. It accepts only the expected screenshot filenames and constructs links to that run's artifact IDs. It does not download artifacts. An unchanged run clears the previous screenshot list, if one exists. The versioned
artifact prefix lets older reporters ignore the new format. The updated reporter still understands older runs.
