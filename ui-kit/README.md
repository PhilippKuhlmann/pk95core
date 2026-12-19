# PK95 UI-Kit

The design of PK95 Core for the **standalone web interfaces** of the PK95 apps. An app without
Core gets the same top bar, sidebar, colours, font, icons, forms, tables, dialogs and toasts as
its pages in Core.

Core itself uses the same sources: `src/theme.css` (colours, radii, component classes) and
`src/pk95.js` (theme toggle, tooltips, confirm dialog, form dialogs, toasts, combobox). The
templates are rendered from Core's Blade components, so they never drift from Core.

## Contents

| Path | What |
|---|---|
| `dist/pk95.css` | The stylesheet: Tailwind with every class Core uses, plus common layout utilities, plus the fonts |
| `dist/pk95.js` | Alpine 3 plus the shared behaviour; `window.pk95` (see below) |
| `dist/theme.js` | Light/dark before the page draws; load it blocking in `<head>` |
| `dist/fonts/` | Space Grotesk |
| `dist/icons.svg`, `dist/icons.json` | The icons (Heroicons outline): sprite and `name → path` |
| `dist/logos/<app>.svg` | The logos of Core and of every app |
| `dist/plans/<app>.svg`, `<app>-dark.svg` | The animated drawing of every app for its login page, light and dark |
| `templates/layout.html` | The page shell: top bar, sidebar, content, toasts, confirm dialog |
| `templates/login.html` | The login page: password, "Angemeldet bleiben", passkey |
| `templates/account.html` | `/account`: the passkeys of the user (behind "Passkeys" in the user menu) |
| `templates/components.html` | Every building block on one page: page header, figures, notices, detail card, switchers, tabs, list, empty state, form, form dialog, confirm, toast |

## Using it in an app

1. **Copy** `ui-kit/dist` of a Core release into the app, for example into `web/ui/` (Go:
   `//go:embed`), and serve it under **`/ui/`**. To update, copy it again from a newer Core tag:

   ```bash
   git -C ~/code/PK95Core archive vX.Y.Z ui-kit/dist | tar -x --strip-components=2 -C web/ui
   ```

2. **Build the pages** from `templates/`. Copy the markup and turn it into the app's own
   template language (Go `html/template`, Jinja, JSX). Replace the placeholders:

   | Placeholder | Value |
   |---|---|
   | `__APP_ID__` | App id, the logo file: `time`, `ad`, `dns`, `dyndns`, `file`, `proxy`, `uptime`, `proxapps` |
   | `__APP_NAME__` | Name after "PK95": `Time`, `AD`, `DNS`, … |
   | `__VERSION__` | Version of the app, e.g. `1.0.3` |
   | `__TITLE__` | Title of the page |
   | `__USER__`, `__USER_INITIALS__` | Signed-in user, its first two letters |
   | `__CSRF__` | CSRF token of the session |
   | `__APP_TAGLINE__` | One line under the login card |
   | `__USERNAME__`, `__ERROR__` | Login page: the name entered, the error after a failed login (the block between `PK95:ERROR` only then) |

   Between `<!-- PK95:NAV -->` stands one sidebar entry per page (`aria-current="page"` and the
   active classes on the current one), between `<!-- PK95:CONTENT -->` the page.

3. **The pages are the pages of Core.** Every app has its pages in Core
   (`app/Modules/<App>/`, `resources/views/modules/<app>/`): same titles, sections, columns,
   texts and order. They are the specification. In Core a Livewire method does the work; in the
   app the page calls its own API with `pk95.api()`, or renders on the server and posts forms.

4. **Classes**: use the classes from the templates and Core's views; they are all in
   `pk95.css`. An app that needs a missing class builds its own CSS with Tailwind 4 from
   `ui-kit/src/theme.css` (`@import 'tailwindcss'; @plugin '@tailwindcss/forms';
   @source "<its templates>"; @import '<copy of theme.css>';`).

## JavaScript

Load the app's own script **before** `pk95.js` and register Alpine components on `alpine:init`:

```html
<script src="/static/app.js" defer></script>
<script src="/ui/pk95.js" defer></script>
```

```js
document.addEventListener('alpine:init', () => {
    Alpine.data('clients', () => ({ items: [], async init() { this.items = await pk95.api('/ui-api/clients'); } }));
});
```

- `pk95.api(path, { method, body })`: `fetch` with JSON, same-origin cookies and the CSRF
  token of `<meta name="csrf-token">` as `X-CSRF-Token`. Rejects with an `Error` carrying the
  server's `error`/`message` and `status`; on 401 it goes to the login page (`data-login-url`).
- `pk95.notice('success' | 'error', text)`: a toast (success hides after 4 s).
- `$store.confirm.ask({ title, text, button, tone: 'red' | 'blue', ok: () => … })`: the
  confirm dialog; or `<form data-confirm="Text" data-confirm-title="…">`.
- Form dialog: the markup of `x-modal` inside `<template x-if="open">`. Only X and "Abbrechen"
  close it, never Esc or a click beside it: they send `pk95-close` up to the page
  (`x-on:pk95-close="open = false"`) and ask first when the form was changed. The form's `submit`
  bubbles up as well. The confirm dialog closes only with its two buttons.
- `data-tip="…"` on any element: tooltip. `$kopieren(text)`: clipboard.
- Switchers (`data-segments`) and tabs (`role="tablist"`) are plain buttons: links (the server
  renders the active one) or Alpine toggling `aria-pressed`/`aria-selected` and the classes
  shown in the template.

## Standalone rules for the apps

- **Off unless configured.** The interface runs only when a password is set:
  `PK95_UI_PASSWORD` (or `PK95_UI_PASSWORD_HASH`, bcrypt) and optionally `PK95_UI_USER`
  (default `admin`). Without it, `/` stays what it is today. Under Core nobody sets it, so
  nothing changes there.
- **Login** `POST /login` (`username`, `password`, `remember`, `csrf_token`), `POST /logout`.
  Session cookie `HttpOnly`, `SameSite=Strict`, `Secure` behind HTTPS. `remember=1`
  ("Angemeldet bleiben") keeps the session 30 days (`Max-Age`), otherwise it ends with the
  browser. Remembered sessions survive a restart (the nightly updates restart the container):
  keep them in the data volume or database (file `0600`, replaced atomically), store only the
  SHA-256 hash of the cookie, drop expired ones. Constant-time comparison and a
  limit after failed logins. Every state-changing request checks the CSRF token (form field
  `csrf_token` or header `X-CSRF-Token`).
- **The API stays as it is**: Core's token keeps working. The interface's own calls use the
  session; the API token never goes to the browser.
- Secrets (passwords, tokens, keys) never go to the browser, not even masked in a value
  attribute; fields for them are write-only.
- German interface, texts as in Core. Light and dark, phone width (375 px) to desktop.
- Documentation: a README section on running it standalone with the interface (`docker run` /
  compose and the variables), and dark/light screenshots of the interface.

## The drawing on the login page

Every app shows its own animated drawing next to the login card: what the app does, in the style
of Core's network plan. `templates/login.html` has the markup: two `<img>` (`/ui/plans/<app>.svg`
and `/ui/plans/<app>-dark.svg`), of which the theme shows one, from `lg` (1024 px) on. Narrower
pages show the card alone.

- Serve the files as `image/svg+xml`, without a login. They need no exception in the content
  security policy (`img-src 'self'` is enough): styles and colours are inside the file.
- Who asked the system for less motion gets a still drawing.
- Names and addresses in them are examples (`example.com`, `192.0.2.0/24`, `203.0.113.0/24`).
  Never draw anything from a real installation: everybody sees this page.
- Sources: `src/plans/<app>.svg` and `src/plans/plan.css`; `npm run ui-kit` writes `dist/plans`.
- An app with its own stylesheet (ProxBackup, Monitoring, Zentrale, Patch) copies only its two
  files and shows them the same way.

## Passkeys

Every interface offers passkeys like Core: on the login page below "Anmelden" ("oder", then
"Mit Passkey anmelden", only there: the user name field has `autocomplete="username"` without
`webauthn`, so the browser suggests no passkey at the top), and on
`/account` (user menu → "Passkeys") a list to add and remove them. The markup is in
`templates/login.html` and `templates/account.html`, the behaviour in `pk95.js`
(`pk95PasskeyLogin`, `pk95Passkeys`). The app implements the server side:

- **Address.** `PK95_UI_URL`, the HTTPS address of the interface (e.g.
  `https://time.example.com`). Relying party id = its host, expected origin = its origin, name
  `PK95 <App>`. Without it, or over plain HTTP, every passkey path answers `404` with
  `{"error": "…"}`: the login page then shows no passkey button and `/account` says why.
- **Library.** Go `github.com/go-webauthn/webauthn`, Python `webauthn` (py_webauthn). Discoverable
  credentials (`residentKey: required`), `userVerification: preferred`, `attestation: none`.
  Check origin, rp id, challenge and the signature counter.
- **Storage** in the app's data volume, for the one interface user: credential id, public key,
  sign count, transports, AAGUID, name (1–60 characters), `created_at`, `last_used_at`; a stable
  random user handle. Never log keys, challenges or credentials.
- **Challenges** live in the session, are single-use and expire after 5 minutes.

| Request | Answer |
|---|---|
| `GET /login/passkey/options` | `{"options": PublicKeyCredentialRequestOptionsJSON}` (empty `allowCredentials`) |
| `POST /login/passkey` `{credential, remember}` | Signed in: `{"redirect": "/"}`, sets `last_used_at`, `remember` as for the password. Unknown or invalid: `422 {"error": "…"}`. Counts against the failed-login limit (`429`) |
| `GET /account/passkeys` | `[{id, name, authenticator, created_at, last_used_at}]`, times in Unix seconds (`last_used_at` `0` when unused), `authenticator` the AAGUID's name or `""` |
| `GET /account/passkeys/options` | `{"options": PublicKeyCredentialCreationOptionsJSON}` (existing ones in `excludeCredentials`) |
| `POST /account/passkeys` `{name, credential}` | `201`; invalid: `422 {"error": "…"}` |
| `DELETE /account/passkeys/{id}` | `204` |
| `POST /account/confirm` `{password}` | `204`; wrong: `422 {"error": "Das Passwort ist falsch."}`, rate-limited |

The `/account/*` paths need the session (`401` without) and the CSRF token. Adding and removing
also need the password confirmed in the last 15 minutes (a password login counts, a passkey login
does not); otherwise they answer `423`, the page asks for the password, posts it to
`/account/confirm` and repeats the request.

## Demo mode

Every app runs as a demo with `PK95_DEMO=1` (`1`, `true`, `yes`, `on`), like Core's
`composer demo`: for the PK95 website, a demo server where visitors click through every app, and
for screenshots.

- **Nothing real.** In demo mode the app touches nothing outside itself: no chrony, Samba, DNS
  server, Docker, Proxmox, Caddy, nftables, mail, webhook or other outgoing connection. Every
  backend is a fake in the app. The interface, the API and the background jobs work as usual
  against it.
- **Sample data** as in Core's demo (`app/Demo/Apps/<App>Demo.php`): same names, numbers and
  states, so the app looks the same standalone and in Core: take the values of the Core demo
  as they are. New values only from the example ranges (`example.com`, `192.0.2.0/24`,
  `198.51.100.0/24`, `203.0.113.0/24`, `2001:db8::/32`) or the Muster GmbH (LAN
  `192.168.10.0/24`, `muster.example`, `muster.internal`). Well-known public names (NTP servers,
  domains in a DNS query log) may appear as sample data; they are shown, never contacted. Times
  are relative to the start (e.g. "vor 5 Minuten"), so they stay current.
- **Fresh on every start.** The data are created anew at each start, in a temporary directory,
  never in the data volume. The demo server restarts the apps every hour.
- **Read-only.** All visitors share one account, so nobody may change what the next one sees.
  Every request that stores, changes, deletes or uploads something answers
  `403 {"error": "In der Demo nicht möglich."}` and the page shows that as a toast. The lock sits
  in one place in front of all routes and locks by default: a new write route is locked until it
  is put on the short list of exceptions (sign-in and sign-out, and tests or previews that only
  show a made-up result and store nothing). Looking, filtering, searching and opening forms work.
  A test calls every write route and checks the answer and that the data are unchanged.
- **Login** user `demo`, password `pk95-demo-2026`, without `PK95_UI_PASSWORD`. The login page
  shows both (the block between `PK95:DEMO` in `templates/login.html`); every page shows the
  demo banner (between `PK95:DEMO` in `templates/layout.html`). Outside demo mode both blocks
  are left out.
- **Also locked**, with the same answer, even where it is a GET: passkeys (the list shows none,
  adding is refused), exporting or downloading secrets, anything that would send something outside. The login limit
  stays on, but counts per address only, never per user name: all visitors share one account. The
  kit's passkey page shows the `error` of a 403 under the form (kit v1.40.1 and later); a 403
  without `error` still reads as an expired session.
- **Under Core** nothing changes: `PK95_DEMO` is ignored when the app runs with Core's token.
- **Start:** one documented command or compose file, e.g.
  `docker run --rm -p 8080:8080 -e PK95_DEMO=1 ghcr.io/philippkuhlmann/pk95-<app>:<version>`,
  and a README section "Demo". A test starts the app in demo mode and checks that no request
  leaves it.

## Building the kit (in Core)

```bash
npm run ui-kit
```

Vite builds `dist/pk95.css` and `dist/pk95.js` (`ui-kit/vite.config.js`), then
`php artisan pk95:ui-kit` adds fonts, `theme.js`, icons and logos and renders the templates.
`tests/Feature/UiKitTest.php` fails when the committed templates no longer match Core's
components: run `npm run ui-kit` and commit.
