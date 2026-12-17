[日本語](ui.md) | **English**

# UI

This document is for developers who work on the Margo Playground web UI (`ui/`). By the end, you will know how screens are put together and where to add what kind of code.

The UI is a single-page application built with Lit and the Red Hat Design System (`@rhds/elements` 5.0.0). It calls only the gateway's management API (`/wfm/v1`) and never talks to devices or flightctl directly. The sections below cover, in order, the file layout, routing and screens, mode-specific behavior, localization, shared helpers, and building and serving.

## File layout

The UI source is compact. These are the central files:

- `src/index.html` is the HTML that loads the fonts, the RHDS token CSS, `styles.css`, and `app.js`.
- `src/app.js` is the entry point. It registers RHDS elements and owns the route table, navigation, screen rendering, and periodic refresh.
- `src/i18n.js` handles language switching (`tr`, `lang`, `setLang`, `locale`).
- `src/lib.js` contains the API client and shared UI components.
- `src/manual.js` is the manual shown on the right side of the screen. It handles opening and closing, resizing, and rendering the documents.
- `src/pages/*.js` are the per-screen modules, and `src/styles.css` holds the screen styles.
- `build.mjs` bundles with esbuild and copies static files; `nginx.conf` handles serving and proxying to the gateway.

Screen components are built with `lit`, `@rhds/elements`, `@rhds/icons`, and `@rhds/tokens`. Markdown rendering uses `marked` and `dompurify`, the manual's diagrams use `mermaid`, and the terminal uses `@xterm/xterm` and `@xterm/addon-fit`. The fonts are Red Hat Display, Red Hat Mono, and Noto Sans JP.

Drawn as a diagram, the dependencies look like this:

```mermaid
flowchart LR
    app["app.js<br/>routes, nav, rendering"]
    pages["pages/*.js<br/>screen modules"]
    lib["lib.js<br/>API, shared components"]
    i18n["i18n.js<br/>tr()"]
    gw["Gateway<br/>/wfm/v1"]
    app --> pages
    app --> lib
    pages --> lib
    pages --> i18n
    lib --> i18n
    lib -- "fetch" --> gw
```

All management API calls go through `api()` in `lib.js`. Because screen modules communicate through it, you do not have to write error handling for each screen. The exception is the terminal screen's WebSocket, which `pages/terminal.js` opens itself.

## Routing and screens

Routing uses the hash (`#/...`). `routes` in `app.js` is a table that maps regular expressions to screen modules. Each time `hashchange` fires, the screen for the matching route is rendered.

### Screen map

The left navigation (`nav` in `app.js`) is divided into four groups: "Start", "Applications", "Fleet", and "Margo platform". The diagram below shows the screens in each group and the main ways you move from one screen to another.

```mermaid
flowchart LR
    subgraph start["Start"]
        home["Home<br/>#/"]
        tour["Margo spec tour<br/>#/tour"]
    end
    subgraph apps["Applications"]
        cat["Application catalog<br/>#/catalog"]
        catd["Details<br/>#/catalog/{repo}"]
        dep["Create deployment<br/>#/deploy/{repo}"]
        dl["Deployments<br/>#/deployments"]
        dd["Details<br/>#/deployments/{id}"]
        cat --> catd --> dep --> dd
        dl --> dd
    end
    subgraph fleet["Fleet"]
        fl["Fleet<br/>#/fleet"]
        dv["Devices<br/>#/devices"]
        dvd["Details<br/>#/devices/{id}"]
        ob["Zero-touch onboarding<br/>#/onboarding"]
        term["Terminal<br/>#/terminal/{id}"]
        obs["Observability<br/>#/observability"]
        dv --> dvd --> term
    end
    subgraph plat["Margo platform"]
        reg["Application registry<br/>#/registry"]
        idn["Identity & trust<br/>#/identity"]
        pg["API playground<br/>#/playground"]
        mon["Interface monitor<br/>#/monitor"]
        conf["Spec conformance<br/>#/conformance"]
        set["Management server settings<br/>#/settings"]
    end
```

The main flow is inside "Applications": pick an app in the catalog, create a deployment, and watch the result on its details screen. This is the backbone of the demo.

Items that show a count (Application catalog, Deployments, Devices) use values from `/overview`. The counts in the navigation are refreshed every 10 seconds with `GET /wfm/v1/overview`.

### Route table

The table below lists the screen module for each hash. Use it when you add a new screen or look for the code behind a screen.

| Hash | Module | Screen |
|---|---|---|
| `#/` | `overview.page` | Home (demo progress, overview of devices and states) |
| `#/tour` | `tour.page` | Margo spec tour (margo.org user stories, explanations per specification area, progress checks; 40 items in total) |
| `#/catalog`, `#/catalog/{repo}` | `catalog.listPage`, `detailPage` | Application catalog and details |
| `#/deploy/{repo}` | `catalog.deployPage` | Create a deployment (form or YAML) |
| `#/deployments`, `#/deployments/{id}` | `deployments.listPage`, `detailPage` | Deployment list and details |
| `#/fleet` | `fleet.fleetPage` | Fleet (state per site, policies, per-site update windows, deployment patterns) |
| `#/devices`, `#/devices/{id}` | `devices.listPage`, `detailPage` | Device list and details, registration, labels, settings. Simulated devices are shown in summary form |
| `#/onboarding` | `fleet.onboardingPage` | Zero-touch onboarding (manufacturers, unclaimed devices, claims, device simulator) |
| `#/terminal`, `#/terminal/{id}` | `terminal.page` | Device terminal ([remote-terminal.md](remote-terminal.en.md)) |
| `#/registry` | `system.registryPage` | Registry and package publishing |
| `#/monitor` | `system.monitorPage` | Interface monitor (event log) |
| `#/identity` | `identity.page` | Identity & trust, rotation |
| `#/conformance` | `system.conformancePage` | Spec conformance |
| `#/observability` | `system.observabilityPage` | Observability (Prometheus metrics) |
| `#/settings` | `system.settingsPage` | Management server settings |
| `#/playground` | `playground.page` | API playground |

Two modules have no route. `params.js` builds the parameter input form from `configuration` in the application description (`margo.yaml`) and validates input with the same rules as the gateway ([Defining Configurable Application Parameters](https://docs.margo.org/specification/applications/application-description/#defining-configurable-application-parameters)). `reset.js` is the dialog opened from "Reset demo" in the header.

### Shape of a screen module

Each screen is an object with a fixed shape. It has two required properties.

`load(params, prev)` is an async function that fetches data; `params` holds the captures from the route's regular expression. `view(data, params, refresh)` is a function that returns a Lit `html` template from the data it receives.

A screen that should refresh periodically sets `poll` to an interval in milliseconds. For example, `devices` and `identity` use 5000. To pause refreshing, for instance while the user is typing, provide `pausePoll()` and return `true`.

The diagram below shows the order in which `app.js` calls a screen module.

```mermaid
sequenceDiagram
    participant H as hashchange
    participant A as app.js
    participant P as Screen module
    participant G as /wfm/v1
    H->>A: Match the route
    A->>P: load(params, prev)
    P->>G: api(...)
    G-->>P: JSON
    P-->>A: data
    A->>A: Check that current.key is unchanged (discard stale responses)
    A->>P: view(data, params, refresh)
    loop Every poll milliseconds (while pausePoll is false)
        A->>P: load → view
    end
```

Notice that `current.key` is checked after the `load` response comes back. If the user has moved to another screen while waiting, the stale response is discarded. This keeps a late response from overwriting the new screen.

To re-render from a screen component, call `state.rerender()`.

## Mode-specific behavior

A single UI build supports both standalone and flightctl. standalone is the reference setup that fully reproduces the Margo specification; flightctl is a setup that makes existing software (flightctl) conform to the Margo specification.

On startup, `app.js` first calls `GET /wfm/v1/info`, stores `mode` in `env.mode`, and only then performs the first routing. Screens use `isFctl()` and `byMode()` to switch behavior ([deployment-modes.md](deployment-modes.en.md#ui)).

Devices in flightctl mode have no Margo management client; the gateway's flightctl adapter plays that role instead. So per-device decisions use not only `isFctl()` but also whether the client has a `flightctlDevice`.

### Screens that change in flightctl mode

The following screens behave differently.

Home (`overview.js`) shows a description of the mode (a setup that makes existing software conform to the Margo specification). It also includes an architecture diagram running from the Margo Gateway (on top) to the flightctl server, and on to the flightctl agent, workloads, and OTEL collector.

Devices (`devices.js`) shows the flightctl device name instead of the SPIFFE ID. It hides the certificate renewal button and the "Polling & downtime" and "Child devices" tabs. The enrollment request approval form has no role selection, and a "flightctl" tab appears in place of the "Host" tab.

Deployments (`deployments.js`) shows a tab with the flightctl representation in place of the "On the device" tab, and includes a table mapping flightctl states to Margo states. In the catalog (`catalog.js`), the deployment flow steps are replaced with conversion to flightctl and state conversion by the adapter.

Identity & trust (`identity.js`) opens with an explanation that Margo certificates are not issued for devices. The terminal (`terminal.js`) shows the flightctl agent's status and logs in its command buttons instead of the Margo client's.

## Localization

The default language is Japanese, and you can switch to English from the header. There are no translation files. Strings are written side by side where they are used, in the form `tr('日本語', 'English')`.

Because both languages sit on the same line, it is hard to fix one and forget the other. The mechanism is just these two lines:

```js
export let lang = localStorage.getItem('margo.lang') || 'ja';
export function tr(ja, en) { return lang === 'en' && en !== undefined ? en : ja; }
```

The chosen language is saved to `margo.lang` in `localStorage` and also reflected in `<html lang>`. Use `locale()` to format dates and numbers; it returns `ja-JP` or `en-US`.

If you omit the second argument, the Japanese text appears even in English mode. When you add a new string, put the Japanese in the first argument and the English in the second.

## Main helpers in lib.js

`lib.js` gathers API calls, formatting, and shared components built on RHDS. Skim this table before writing a new screen so you do not build the same thing twice.

| Category | Helpers | Contents |
|---|---|---|
| API | `api(path, opts)` | Calls `/wfm/v1` + `path`. `opts.body` is converted to JSON (`FormData` is passed as-is). On error, throws an exception carrying `error.status` and `error.fields` |
| Mode | `env`, `isFctl()`, `byMode(fctl, standalone)` | Switching behavior by deployment mode |
| Notifications | `toast()`, `confirmBox()`, `errorText()` | Notifications, confirmation dialogs, error message formatting |
| Formatting | `ago()`, `dur()`, `fmtTime()`, `short()`, `shortDigest()`, `fmtNum()` | Times, durations, IDs, digests, numbers |
| State | `STATES`, `stateLabel()`, `stateTag()`, `lifecycle()`, `stateColors` | Display of Margo deployment states ([Status Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes)) |
| Device | `isOnline()`, `devStatus()`, `sysInfo()`, `fctlStatus()`, `osBadge()`, `modeTag()` | Device state and information. `sysInfo` uses flightctl's information, or the profile extension's `host` if that is missing (in flightctl mode, `host` is created by the adapter) |
| Layout | `pageHeader()`, `specNote()`, `specRef()`, `empty()`, `icon()`, `seg()` | Headings, specification notes, empty states, icons, segmented toggles |
| Code display | `code()`, `json()`, `editor()`, `toYAML()`, `markdown()` | YAML / JSON highlighting, editor, Markdown (sanitized with DOMPurify) |
| Charts | `donut()`, `spark()` | State donut charts, small metric sparklines |
| Placement constraints | `exprText()`, `placementView()`, `reasonText()` | Human-readable display of placement constraints and decision reasons |

## Building and serving

The UI is built by running `node build.mjs` in a `node:22` container and served by `ubi9/nginx-124` (`images/ui/Containerfile`). The diagram below shows which files the source turns into and how nginx serves them.

```mermaid
flowchart LR
    src["ui/src<br/>app.js, pages, lib.js"] -- "esbuild<br/>minify, es2022" --> js["dist/app.js"]
    static["index.html, styles.css, favicon.svg"] --> dist["dist/"]
    icons["@rhds/icons"] --> di["dist/icons/(set name)/"]
    tokens["@rhds/tokens, rh-table CSS, fonts"] --> dv["dist/vendor/"]
    js & dist & di & dv --> ng["nginx (ubi9/nginx-124)<br/>:8080 → host :8800"]
    ng -- "proxies /wfm/" --> gw["margo-gateway:8080"]
```

### What build.mjs does

`build.mjs` works in this order:

1. Bundles `src/app.js` with esbuild into a single ES module, `dist/app.js` (`minify`, `target: es2022`, CSS loaded as strings).
2. Copies `index.html`, `styles.css`, and `favicon.svg` to `dist/`.
3. Copies the RHDS icons to `dist/icons/<set>/`. `rh-icon` dynamically loads `/icons/<set>/<name>.js` at runtime (`RhIcon.resolve` in `app.js`).
4. Copies the RHDS token CSS, the `rh-table` CSS, and the fonts to `dist/vendor/`.
5. For the manual, copies the Markdown in `docs/user/` and `docs/developer/` (Japanese and English) to `dist/manual/`, and `docs/images/` to `dist/manual/images/`. It writes each document's path, group, and Japanese and English titles to `dist/manual/index.json`, and copies `mermaid.min.js` from `mermaid` to `dist/vendor/`. The documents' location comes from the environment variable `DOCS_DIR` (default `../docs`); `images/ui/Containerfile` copies `docs/` to `/docs` and passes it.

When you change a document, rebuild the UI to update the manual.

### Showing the manual

The manual is rendered into `#manual` in `index.html`, separately from `app.js`. While it is open, `body` has the class `manual-open`, and `main.content` leaves room on the right equal to the CSS variable `--manual-w`. Dragging the handle on the boundary rewrites this variable. The page side never gets narrower than 560 pixels.

Because the page becomes narrower than the window, `main.content` is a container (`container-name: page`). Layouts switch with `@container page`, following the page width instead of the window width.

Documents are turned into HTML with `marked` and sanitized with `dompurify` before they are shown. Headings get anchors by the same rules as GitHub, so links to `#heading` inside the documents work as they are. Relative links between documents open inside the manual, and `mermaid` code blocks become diagrams once `mermaid.min.js` is loaded the first time it is needed.

The spec tour (`pages/tour.js`) keeps, in `MANUAL`, the document and heading (Japanese and English) that explain each item, and opens that heading with `openManual()`. When the manual is opened with "Manual" at the top right, `PAGE_DOCS` in `manual.js` picks the document that matches the current page.

### Manual screenshots

The manual explains operations with numbered screenshots (`docs/images/screens/ja/`, `docs/images/screens/en/`). They are taken from the running UI with `tools/manual-screenshots/run.sh`.

`run.sh` runs `shoot.mjs` in a Playwright container (`mcr.microsoft.com/playwright`). For each screen, `shoot.mjs` holds the URL to open, the operations to do first, the elements to number, and the area to cut out. Elements are named by their Japanese label; for the English pictures, the English label is looked up from `tr('日本語', 'English')` in `ui/src`. One definition therefore serves both languages. The pictures are reduced to 256 colors with `pngquant` to keep them small.

Taking the pictures leaves the demo as it was: dialogs are closed and forms are not saved. The exceptions are the API playground's first request, which creates its virtual device, and one run of the conformance checks. With `ONLY=fleet,devices`, only those screens are taken again. Rebuild the UI afterwards to put them in the manual.

### nginx configuration

`nginx.conf` handles both static file serving and proxying to the gateway in one place.

`/` serves static files and falls back to `index.html` if a file is not found (`Cache-Control: no-cache`). Only `/manual/` returns 404 for a missing file. `/icons/` and `/vendor/` are cached for one day.

`/wfm/` is proxied to the gateway with a 120-second timeout. The terminal path `~ ^/wfm/v1/clients/[^/]+/console$` is the one exception: it is proxied as a WebSocket, passing `Upgrade`, with a 3600-second timeout and no buffering.

The proxy target is `http://margo-gateway:8080` on `margo-net`. The name is resolved on every request through the podman network's DNS (`resolver 10.89.150.1`). So even if the gateway restarts and its IP changes, you do not need to restart the UI. Note that this `:8080` is the same port the host exposes as `127.0.0.1:8480`.

The UI container listens on `:8080` and is published on the host's `:8800`. After changing the UI, rebuild it with `deploy/30-margo.sh --only ui`.
