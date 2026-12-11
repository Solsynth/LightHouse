# SnFS (web)

The built-in web client for the Solar Network File System. A desktop-like file
manager built with Vue 3, Pinia, Vue Router, Tailwind 4 and daisyUI, styled as
the quiet sibling of the Solar Network console: Nunito, a neutral lavender-gray
ground, one indigo signal, and islands of tonal surface instead of borders and
dividers. See [`docs/design-system.md`](docs/design-system.md) for the UI design
system.

## Requirements

- [Bun](https://bun.sh/) (the repository's lockfile is `bun.lock`)
- A running DysonFS API

## Develop

```sh
bun install
bun run dev
```

The dev server proxies `/api` and `/health` to `http://localhost:8080`. Point it
elsewhere when the API runs on another port:

```sh
DYSON_API_TARGET=http://localhost:8081 bun run dev
```

Because the session cookie is `HttpOnly`, the browser must reach both the app
and the API on the same origin. In development that means going through the
Vite proxy rather than calling the API host directly.

## Signing in

The drive has no login form. Signing in opens the identity console's shared page
(`https://id.solian.app/sign-in?redirectUri=…`), which sets the `AuthToken`
cookie for the whole `solian.app` domain and hands the browser back to the
drive. Point `VITE_AUTH_URL` at another page when the identity host differs:

```sh
VITE_AUTH_URL=http://localhost:8080/sign-in bun run dev
```

That only works when the page and the drive share the cookie's domain — an
unshared host signs the person in and then drops them on a signed-out drive.


## Public file links

A file marked public has a clean anonymous address:

```
https://fs.solian.app/files/<file-id>
```

That route always serves files policy marks public. A signed-in caller also
reaches the private files it may read (its own, granted files, and files owned
by a workspace it belongs to); anyone without a grant gets the same 404 as a
missing file, so the route never confirms a private object exists. The
authenticated `/api/files/<id>` surface stays the API route for private files
and studio operations.

## Reading file bytes in the browser

`GET /api/files/<id>/url` returns a short-lived signed storage URL (and its
expiry) to a caller that may read the file. Text previews ask for that link and
then fetch it with `credentials: 'omit'`: storage answers CORS with
`Access-Control-Allow-Origin: *`, which browsers reject for a credentialed
request. Never follow `/open`'s cross-origin redirect with `credentials:
'include'`; use the link endpoint instead.

## Previewing documents

PDF pages render with [`pdfjs-dist`](https://www.npmjs.com/package/pdfjs-dist);
`.docx`, `.xlsx` and `.pptx` packages render with
[`@silurus/ooxml`](https://ooxml.silurus.dev/) (Rust/WASM + Canvas). Both read
the original bytes through `GET /api/files/<id>?original=1`, so the request
carries the session cookie or the `Authorization` header a host injects. The
renderers are imported on demand: opening a non-document file never downloads
the PDF worker or an Office parser.

The drive's tab is `/file/<id>`. A host application that wants a full-window
viewer opens `/preview/<id>` (or `/preview?id=<id>`) in its webview. That route
renders no drive shell and no session gate, and the address carries no token —
the host authorizes every request with its `Authorization` header. Discovery:

- `GET /api/preview` is public: it returns the `route`, an absolute
  `url_template`, the accepted `kinds` and `extensions`, and
  `auth: "authorization"`.
- `GET /api/files/<id>/preview` follows the file-info read policy and returns
  the file's `kind`, `previewable` flag, and absolute preview `url`.

Document kinds are `pdf` and `office` (`docx`, `xlsx`, `pptx`), alongside the
existing image, video, audio and text surfaces. Legacy `.doc`/`.xls`/`.ppt` and
OpenDocument packages are not part of the default bundle.

## Editing text in the browser

A text preview can be edited in place. Saving sends the whole buffer to
`PUT /api/files/<id>/content`: the file keeps its id, name, parent and
permissions, and the worker rehashes it and rebuilds its derivatives. The
bsdiff `PATCH /api/files/<id>/content` path is not used, because it requires an
active WebDAV/WOPI lock the console does not hold.

## Uploading file bytes in the browser

Uploads use the presigned direct path: `POST /api/files/upload/prepare`, one
`PUT` per file (or per 5 MiB part for files over 64 MiB), then
`POST /api/files/upload/<task-id>/complete`. The bytes go straight from the
browser to the bucket, and multipart parts upload three at a time.

The bucket's CORS policy must allow `PUT` from the console origin and the
`Content-Type` request header. When the API answers `use_proxied_upload`, the
storage host is unreachable from the browser, or the presigned transfer fails,
the client falls back to `POST /api/files/upload/direct`, which stages the
bytes through the API and works with every pool.

## Scripts

| Script               | Purpose                                            |
| -------------------- | -------------------------------------------------- |
| `bun run dev`        | Vite dev server with API proxy and HMR             |
| `bun run build`      | Type-check then build the production SPA to `dist` |
| `bun run preview`    | Serve the production build locally                 |
| `bun run type-check` | `vue-tsc` project build                            |
| `bun run lint`       | oxlint + ESLint (both with `--fix`)                |
| `bun run format`     | oxfmt the `src` tree                               |
| `bun run test:unit`  | Vitest (add `--run` for CI)                        |

## Deploying

`bun run build` produces `web/dist`. The master serves that directory at `/`
(`web.staticDir`, default `web/dist`) with a history fallback to `index.html`,
so the SPA and the API share an origin and the session cookie stays
first-party. `make start` from the repo root builds both and runs the master;
the Docker image does the same in a Bun build stage.

The console calls same-origin `/api` unless the master injects a runtime
`web.apiBase`. That value is the full prefix for its API calls, including the
`/api` path when the gateway has one (for example Blade's
`https://blade.example.com/drive/api`), so one build can follow the deployment
without a rebuild. A cross-origin gateway must allow the console origin with
credentials.

Images, video, audio, PDF and Office documents render from the file's own
bytes: the web client does not request on-the-fly media transforms. Non-image
cards still use the pre-generated small thumbnail, because an `<img>` cannot
paint a video or PDF directly.

## File picker for other apps

`/picker` is a second page of this build: a file browser an app embeds in a
frame to let a person pick a file without leaving that app. The drive's session
cookie stays with the drive, so the host page never handles a token or proxies
file bytes.

```html
<script src="https://fs.solian.app/picker/snfs-picker.js"></script>
<script>
  const files = await openSnfsPicker(
    { frameUrl: 'https://fs.solian.app/picker', dialogTitle: 'Attach a file' },
    { view: 'files', multiple: true, mimeTypes: ['image/*'], upload: true },
  )
  // files[0].url is same-origin with the drive and carries the cookie
</script>
```

`openSnfsPicker` resolves with an array: the chosen `PickerFile`s, or an empty
array when the person cancelled. `frameUrl` is the only required config.

### Options

| Option          | Type                                   | Meaning                                          |
| --------------- | -------------------------------------- | ------------------------------------------------ |
| `view`          | `'files' \| 'folders' \| 'any'`        | What may be chosen. Default `files`.             |
| `multiple`      | `boolean`                              | Allow more than one. Default `false`.            |
| `mimeTypes`     | `string[]`                             | e.g. `['image/*', 'application/pdf']`.           |
| `kinds`         | `string[]`                             | `image`, `video`, `audio`, `document`, `data`, … |
| `extensions`    | `string[]`                             | e.g. `['png', 'jpg']`.                           |
| `startFolderId` | `string \| null`                        | Folder to open; `null` is the drive root.        |
| `upload`        | `boolean`                              | Offer an upload control and a drop target.       |
| `title`         | `string`                               | Heading inside the frame.                        |
| `description`   | `string`                               | One line under the heading.                      |
| `theme`         | `'auto' \| 'dark' \| 'light'`          | Frame theme. Default `auto`.                     |
| `locale`        | `'en' \| 'zh-CN'`                      | Frame language.                                  |

The second argument may also be `{ options, token }` when the host is on
another site (see *Cross-site embeds* below).

Folders stay navigable even when `view` is `files`: a file that the options
refuse is drawn muted with the reason, so an empty folder can explain itself.

### Two sources

The panel has two tabs. **Drive** is the indexed folder tree; **Unindexed** is
the signed-in account's uploads that have no place in that tree.

With `upload: true` a drop or the file dialog targets the active source:

- **Drive** uploads into the open folder (`index=true` and that folder's
  `parent_id`; the root when no folder is open), so the new row becomes a
  normal drive entry.
- **Unindexed** uploads with `index=false` and no parent, so it stays in
  `files/unindexed` and out of the drive tree. The new row is held locally
  until the listing catches up.

Either way the new row arrives selected and is handed back on confirm. Visited
folders stay in a small per-frame cache: going back paints instantly and
refreshes in the background after a few seconds. The frame is reused by the
SDK, so reopening it starts from the requested folder without repaying the
previous walk.

### Frame protocol

The SDK is a convenience over two messages, both tagged
`{ channel: 'snfs-picker' }` and both restricted to the drive's origin:

| Direction | Message                                       | Effect                          |
| --------- | --------------------------------------------- | ------------------------------- |
| host →    | `{ type: 'picker:open', options }`            | Start (or restart) a request.   |
| host →    | `{ type: 'picker:close' }`                    | Dismiss.                        |
| frame →   | `{ type: 'picker:ready' }`                    | Frame mounted.                  |
| frame →   | `{ type: 'picker:signed-out' }`               | Person must sign in first.      |
| frame →   | `{ type: 'picker:action', action, files? }`   | `picked` with files, or `cancelled`. |

The frame answers only to the origin in its referrer, and only to messages from
`window.parent`, so a page that frames it without being the host cannot read a
selection. `/picker?view=…&mime=…&multiple=1` opens the same surface with the
request already in the URL, for a host that would rather not script anything.
`/picker-demo.html` in a dev build is a working example of all of it.

### Cross-site embeds

DysonFS does not set `AuthToken`; Stargate sets it with `Path=/`,
`SameSite=Lax` on `[auth] cookieDomain`. Browsers refuse `SameSite=Lax` cookies
in a cross-site frame, so a host on another site cannot authenticate the frame
with the cookie. Hand the frame a bearer token instead:

```js
const files = await openSnfsPicker(
  { frameUrl: 'https://fs.solian.app/picker' },
  { options: { view: 'files', mimeTypes: ['image/*'] }, token: accessToken },
)
```

The token travels in the `picker:open` message — never in the frame URL — and
the frame sends it as `Authorization: Bearer` on every API call, uploads
included. A same-site host omits it and keeps using the cookie.

The frame reports `picker:signed-out` only after a short grace period, so a
token host that answers a fraction late is not torn down as anonymous.

## Layout

```
index.html               the drive
picker.html              the picker frame a host embeds
picker-demo.html         a host page that shows the embed working
src/
  assets/main.css        design tokens and component classes
  components/            app shell, sidebar, file table/grid, inspector, dialogs
  components/picker/     the picker panel and its compact session gate
  lib/                   API client, formatting, file kinds
  lib/picker/            frame protocol, acceptance rules, embed SDK
  picker/                the picker page's app and entry
  stores/                session, vault (drive state), upload, ui, notice
  views/                 DriveView, StorageView
```
