# Native UI screenshot review

The **UI screenshots** pull request workflow renders the Manage Library folder picker and command palette at 1200 × 800 in light mode. Both revisions use the same MyGo Tester capture and pinned fonts. The fixture uses the real backend with a disposable library, two local mod archives, and a fixed folder tree. The comparison starts once both revisions contain MyGo.

The workflow compares decoded pixels. It saves only changed scenes: the before PNG, after PNG, and a diff with changed pixels in pink. GitHub hosts downloads for 14 days. This comparison is a review aid, separate from the test gate.

## Activation and trust

The **UI screenshot comment** workflow starts after its workflow and script land on the default branch. Before that, open the capture workflow run for its artifacts. After activation, a new comparison on a same-repository pull request creates or updates one GitHub Actions comment. Fork pull requests retain artifacts on their runs.

The capture workflow uses a read-only token and no repository secrets. The comment workflow loads default-branch code and reads GitHub run, pull request and artifact metadata. It accepts only the expected screenshot filenames and constructs links to that run's artifact IDs. It does not download artifacts. An unchanged run clears the previous screenshot list, if one exists.
