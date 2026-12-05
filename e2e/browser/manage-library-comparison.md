# Manage Library comparison

Reference: Wails commit `afe58978b6c8430f48686bedb531d09a2c268db0`,
server build. MyGo starts from commit `e44c105b609e4d8680b247cb5f9655b7510ba853`
and includes the footer spacing and policy control geometry changes in this branch. Both runs used
equivalent disposable game fixtures and real server backends. Values below are
CSS pixels at device scale 1. Wails bounds come from DOM `getBoundingClientRect`;
MyGo bounds come from the edges in browser screenshots because the web renderer
does not publish the MyGo accessibility tree to the DOM. Screenshot bounds are
rounded to the nearest pixel.

| State and control | Wails x, y, width, height | MyGo x, y, width, height |
| --- | --- | --- |
| 1408×878 empty dialog | 164, 372, 1080, 134 | 164, 372, 1080, 134 |
| 560×878 empty dialog | 24, 372, 512, 134 | 24, 372, 512, 134 |
| 1408×878 populated dialog | 164, 132, 1080, 613 | 164, 133, 1080, 613 |
| 1408×878 runtime select | 482, 479, 308, 32 | 482, 478, 308, 32 |
| 1408×878 deployment select | 482, 543, 269, 32 | 482, 542, 269, 32 |
| 560×878 populated dialog | 24, 53, 512, 773 | 24, 53, 512, 772 |
| 560×878 runtime select | 62, 633, 308, 32 | 62, 633, 308, 32 |
| 560×878 deployment select | 62, 697, 269, 32 | 62, 697, 269, 32 |

The vertical gap between runtime and deployment selects is about 32 px in both
versions at both widths. The controls remain within the dialog at both widths.
Their sizes and alignment match within about 1 px in the populated state, and
the measured empty dialog bounds match. Other visual details still differ; this
is not exact pixel parity.
MyGo's close hit target is 32×32; Wails measures 16×16.

At narrow width both dialogs scroll to the footer. After the spacing change,
the screenshot-measured gap from the policy panel bottom to the footer divider
is about 21 px in MyGo and 20 px in Wails; before the change it was about 90 px
in MyGo. Long library paths are ellipsized in both runs.

In Wails, opening the empty dialog focused Add library and Tab moved focus to
Close. In MyGo, Tab visibly outlined Close; browser DOM focus remained on the
renderer textarea, so DOM focus alone cannot identify the MyGo control. Escape
dismissed both dialogs. In the Linux-simulated test build, ArrowDown and Enter
selected the runtime and the resulting policy was saved and reopened. That
simulated-host result is not evidence of production behavior on native Linux.
