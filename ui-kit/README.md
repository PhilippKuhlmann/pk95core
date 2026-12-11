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
| `templates/layout.html` | The page shell: top bar, sidebar, content, toasts, confirm dialog |
| `templates/login.html` | The login page |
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
- Form dialog: the markup of `x-modal` inside `<template x-if="open">`. Esc, the backdrop and
  "Abbrechen" send `pk95-close` up to the page (`x-on:pk95-close="open = false"`) and ask
  first when the form was changed. The form's `submit` bubbles up as well.
- `data-tip="…"` on any element: tooltip. `$kopieren(text)`: clipboard.
- Switchers (`data-segments`) and tabs (`role="tablist"`) are plain buttons: links (the server
  renders the active one) or Alpine toggling `aria-pressed`/`aria-selected` and the classes
  shown in the template.

## Standalone rules for the apps

- **Off unless configured.** The interface runs only when a password is set:
  `PK95_UI_PASSWORD` (or `PK95_UI_PASSWORD_HASH`, bcrypt) and optionally `PK95_UI_USER`
  (default `admin`). Without it, `/` stays what it is today. Under Core nobody sets it, so
  nothing changes there.
- **Login** `POST /login` (`username`, `password`, `csrf_token`), `POST /logout`. Session
  cookie `HttpOnly`, `SameSite=Strict`, `Secure` behind HTTPS. Constant-time comparison and a
  limit after failed logins. Every state-changing request checks the CSRF token (form field
  `csrf_token` or header `X-CSRF-Token`).
- **The API stays as it is**: Core's token keeps working. The interface's own calls use the
  session; the API token never goes to the browser.
- Secrets (passwords, tokens, keys) never go to the browser, not even masked in a value
  attribute; fields for them are write-only.
- German interface, texts as in Core. Light and dark, phone width (375 px) to desktop.
- Documentation: a README section on running it standalone with the interface (`docker run` /
  compose and the variables), and dark/light screenshots of the interface.

## Building the kit (in Core)

```bash
npm run ui-kit
```

Vite builds `dist/pk95.css` and `dist/pk95.js` (`ui-kit/vite.config.js`), then
`php artisan pk95:ui-kit` adds fonts, `theme.js`, icons and logos and renders the templates.
`tests/Feature/UiKitTest.php` fails when the committed templates no longer match Core's
components: run `npm run ui-kit` and commit.
