# PK95 Core

One Go program with the web interface built in. Central web UI that starts the PK95 apps as Docker containers
(Docker Engine API over the mounted socket) and shows their pages through Core modules.

- Run tests: `go vet ./... && go test ./...` (Docker, registry and apps are faked; `go test ./internal/web` takes
  minutes, pick tests with `-run` while working)
- Format: `gofmt -w .`; after a change to a `.templ` file run `templ generate` and commit the `_templ.go` file
- Build assets: `npm run build` (Tailwind and Vite, written to `public/build` and embedded in the program, needed
  before the first `go build`)
- Run with sample data, without Docker: `PK95_DEMO=1 go run .`
- Look: the PK95 design in `public/pk95/` (a copy, never edit it here). Use the blocks of `internal/ui` and the `pk-`
  classes, Tailwind only for layout and spacing, colors only by their names from `resources/css/app.css` (`bg-panel`,
  `text-muted` …). `internal/ui/design_test.go` checks it.
- UI language: German. Code/comments: English.
- App contract: `docs/app-protocol.md`. Change it only together with the apps.
- New app: `catalog/<id>.yaml`, the module in `internal/apps/modules.go`, its pages in `internal/modules/<app>/`,
  registered in `internal/web/web.go`, sample data in `internal/demo/<app>.go`.
- How pages, packages and the demo mode work, and the rules for a page: `docs/go-rewrite.md`.
- The database and `app.key` keep the formats of 1.x (Laravel), so an installation can go back to 1.43: change the
  schema only by adding.
- Public repository: only example values (`example.com`, `192.0.2.0/24` …), never real addresses or names.
