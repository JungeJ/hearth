# Browser tests (Playwright)

These tests drive the real Go server, with the web app inside, in a real browser:

| Spec                                | Covers                                                               |
| ----------------------------------- | -------------------------------------------------------------------- |
| `auth`                              | sign in and out, invite-only sign-up                                 |
| `map`, `places`, `activity`         | map and members, a member's day, places, activity                    |
| `settings`                          | sharing, family name, history, data export                           |
| `connect`                           | connecting a phone up to its first location                          |
| `invite`                            | inviting someone, who then joins                                     |
| `private-map`, `private-map-manage` | using and downloading the private map                                |
| `a11y`                              | accessibility (axe, WCAG 2.1 A + AA): serious problems fail the test |

Each test runs in light and dark mode, as a Pixel 7 in Chromium and an iPhone 13 in WebKit. `global-setup.ts`
starts the server on a free port with a made-up family and a fixed date.

```bash
make web-embed && (cd server && go build -o /tmp/hearth ./cmd/hearth)
cd web
npx playwright install chromium webkit
HEARTH_BIN=/tmp/hearth npx playwright test

# With a Chromium that is already installed (only the Chromium tests):
HEARTH_BIN=/tmp/hearth CHROMIUM_PATH=/usr/bin/chromium npx playwright test
```
