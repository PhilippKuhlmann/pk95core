# PK95 Core in Go (2.0)

Core moves from PHP/Laravel to a single Go program. Look, behaviour, app protocol, image name, port,
volumes and environment variables stay the same. Work happens on the branch `go`; 1.43.x stays on
`main`. The PHP code stays in the branch as the reference until the last page is done, then it goes.

No release tag before the owner has seen every page and agreed: a tag installs itself at night.

## Decisions

| Topic | Decision | Why |
|---|---|---|
| Database | the SQLite file of 1.x, same tables and formats (`internal/store`) | the first start takes over everything, going back to 1.43 stays possible |
| Encrypted values | Laravel's format with the same `app.key` (`internal/laravel`) | app tokens and channel secrets keep working both ways |
| Signing in | same password hashes, passkeys and "Angemeldet bleiben" cookie | nobody has to sign in anew on a remembered device; other browsers sign in once |
| Interactive pages | Livewire's browser script stays, `internal/live` speaks its protocol | the pages behave exactly as before, Alpine code and wire: attributes are taken over as they are |
| Templates | [templ](https://templ.guide), one function per Blade component | checked by the compiler; attributes like `wire:model.live` and `x-on:click` work as written |
| Styles and scripts | Tailwind and Vite as before, built files embedded in the program | the UI kit for the other apps keeps coming from here |
| Background work | goroutines: scheduler, two workers, the table of jobs only for work that must survive a restart | no supervisor, nginx, php-fpm |
| Container | one static program, starts as root only to prepare the Docker socket, then runs as uid/gid 82 | files in the volume keep the owner 1.x gave them (www-data in Alpine) |

## Packages

- `internal/laravel` encryption, cookies of 1.x
- `internal/store` database, settings, users, sessions
- `internal/live` interactive pages
- `internal/ui` templ components (from `resources/views/components` and `layouts`)
- `internal/uikit` the UI kit of the other apps: templates from the same components, icons, logos, drawings
- `internal/web` routes, sign-in, pages of Core
- `internal/docker`, `internal/registry`, `internal/catalog`, `internal/version` Docker, the image registry
  and what is in the catalog
- `internal/tasks` work in the background, kept in the database (table `tasks`); `internal/events` the event log
- `internal/apps` install, control, back up, restore and update apps, the maintenance window and Core's own update
- `internal/automation`, `internal/notify` links between apps and notifications; `internal/certsync` the keys
  of the SFTP user for certificates
- `internal/modules` what all app pages share: loading with a skeleton, requests to the app and its errors at the
  fields, lists kept per version, states in words, write-only secrets, warnings, sections, charts
- `internal/modules/<app>` the pages of one app (from `app/Modules/<App>` and `resources/views/modules/<app>`)
- `internal/figures` the numbers of the apps for the dashboard and the list of problems; `internal/chart` the
  geometry of the bar charts; `internal/country` names and flags
- `internal/passkeys` passkeys in the table and format of 1.x; the checks come from
  [go-webauthn](https://github.com/go-webauthn/webauthn)
- `internal/boot` rights of the files and the Docker socket; after that Core gives up root
- `internal/demo` sample data, `internal/readonly` marks the requests of a demo's visitors

## Order

1. Foundation: database, encryption, live pages, sign-in, layout, settings page
2. Services: Docker, catalog, install, updates, backups, maintenance window, events, notifications, automation
3. Pages of Core: dashboard, apps, events, notifications, automation, updates, profile with passkeys
4. Modules, small to large: Uptime, Time, DynDNS, File, DNS, AD, Proxy, ProxApps (done)
   - PK95 ProxApps is rewritten in Go as well. Its ten pages came from the PHP app (`/api/bridge`); here they
     are built for the API of the new ProxApps (`docs/proxapps-api.md`). Compared with 1.x against the sample
     cluster of the old app and run against the new ProxApps, also while it deploys, updates,
     rolls back and removes on a made-up cluster. Not yet with a real one.
   - PK95 AD and PK95 File stay Python because of Samba.
5. Demo mode and UI kit (done): `npm run ui-kit` needs Node and Go, no PHP
6. Image, update from 1.43 and back (done), comparison of old and new, release

## Demo mode

`PK95_DEMO=1 go run .` starts Core with sample data, all eight apps included; nothing leaves the process.
Database, key and files lie in a new temporary directory, so every start is fresh, and an existing
installation is never touched.

- `demo.Backend` replaces the network: it answers for Docker and for the API of every app. Any other address
  is a 404. The data is that of 1.x, also the random numbers (`random.go` is the generator of PHP), so the
  pages of both can be compared. Only PK95 ProxApps is new, for the API of its version 2.0.
- Visitors change nothing. A request is refused in four places that do not rely on each other: routes and
  actions (`internal/web/demo.go`), `store.PutSetting`, and the backend for everything that would reach an app
  or Docker. Actions of Core's own pages are locked unless `openActions` names them, so a new one starts locked.
  An action on the page of an app that stores something in Core itself belongs into `lockedActions`.
- `PK95_DEMO_WRITABLE=1` takes the lock off for development. Changes are then remembered until the next start.
  Never set it on a public server.
- A new app gets a `sample` in `internal/demo/<app>.go` and an entry in `samples`; the test that opens every
  page of every app finds it by itself.

## Update from 1.43 and back

- 2.0 adds the tables `web_sessions` and `tasks` and changes nothing else. `store.keepCopy` saves the database
  once before that (`database-vor-2.0.sqlite`); without the copy Core does not start, and the helper of the
  update brings 1.43 back.
- Work 1.43 had queued (`jobs`) is not continued. An interrupted activation or backup counts as failed, as after
  every restart of 1.x.
- The live pages keep the address they had in 1.x, so a page that stayed open asks to reload in both directions.
- `TestUpgradeAndBack` (`internal/web/upgrade_test.go`) runs both versions on the same data: 1.43 fills every
  table (`tools/upgrade/old.php`), 2.0 takes over, is used, 1.43 reads everything again, 2.0 starts once more.
  The job "upgrade" on GitHub does it with the images, the update button of 1.43 and PK95 Uptime as a container
  (`tools/upgrade/ci.sh`).
- 1.43 installs neither Core 2.0 nor ProxApps 2.0 by itself: a new major version, and its module wants ProxApps
  below 2.0.

## What the services do differently from 1.x

- A second task for an app waits until the first is done; 1.x dropped it.
- Updates run strictly one after another; 1.x had two workers.
- Stopping an app or backing it up is never reported as "außerhalb von Core gestoppt".
- After a restart in the middle of a backup the app is started again and the backup counts as failed.
- Core's own update also waits for the backups of the maintenance window.
- A removed deployment whose proxy host or monitors could not be deleted, because the app does not run, says
  so; 1.x forgot them silently.
- Status pages that get a new domain wait seven days for its DNS again; 1.x counted from the first domain.
- A link keeps its state when PK95 Proxy does not answer once; 1.x showed it as waiting for DNS.
- With the encryption "tls" a mail password is never sent to a server that offers no TLS.

## What the pages do differently from 1.x

- Removing an app on its page always keeps the data; no button offered anything else.
- A second click on "Aktualisieren" or "Jetzt sichern" is refused while something runs for the app.
- The dashboard names a certificate without a domain by its name ("Zertifikat für Eigenes ist abgelaufen").
- Requests without a known country no longer count as a country reached.
- A new password also counts wrong attempts, together with the question for the password before passkeys change.
- With an IP address as `APP_URL` there are no passkeys (browsers refuse them), the account page says why.
- "Adresse ändern" of PK95 Time says so when the network of the app cannot be read, instead of an empty form.
- On a phone the pages with wide tables (PK95 DNS, automation) no longer move sideways, only the table does.
- "Testen" of the upstreams first forgets the errors of an earlier test.
- The fields for a password, also that of the setup of PK95 AD, have an eye to show what was typed. After an
  error the text stays in the field.
- Numbers of the password policy of PK95 AD go to the app as typed, which refuses them; 1.x made a 0 of them.
- When the list of policy settings cannot be read while saving, nothing is dropped: the window stays open.
- Settings, security, error pages and web firewall of PK95 Proxy save nothing before they have read what the
  panel has.
- The private key of an own certificate and the passwords of an access list never travel in the state of a page.
- The certificates page says so when Core cannot read the files of certsync.

## Rules for moving a page

- Every public property becomes a field with a `live` tag; `#[Locked]` becomes `,locked`, `#[Url]` a
  `url` tag. Values from the app's API that only the view needs stay without a tag.
- Every public method the browser calls goes into `Options.Actions`. Nothing else is callable.
- Arguments from the browser are input: check them, also ids.
- Conditional elements next to each other need a `wire:key` (Blade marked them for the script, templ does not).
- A typed secret is never a field: the script sends it as the argument of `save` (`modules.Secrets`).
- A field and an action of a page never share a name: in the browser both are `$wire.name`. Core does not
  start with such a page.
- Look at a page after changing to it with a link, too (`wire:navigate`), not only after loading it.
- Texts are taken over word by word. A page is done when its PHP tests exist in Go and its picture
  matches the old one in light, dark and at 390 px.

## Comparison

The old Core in demo mode and the new one in demo mode show the same sample data. A script opens every
page in both and compares text, structure and picture.
