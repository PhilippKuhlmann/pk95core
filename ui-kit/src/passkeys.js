import { browserSupportsWebAuthn, browserSupportsWebAuthnAutofill, startAuthentication, startRegistration } from '@simplewebauthn/browser';

/*
 * Passkeys of the standalone interfaces (ui-kit/README.md → Passkeys): sign-in on the login page
 * (pk95PasskeyLogin) and adding and removing them on /account (pk95Passkeys). The app's server
 * holds the challenge and checks the answer; the paths are the same in every app.
 */

const PATHS = {
    loginOptions: '/login/passkey/options',
    login: '/login/passkey',
    list: '/account/passkeys',
    registerOptions: '/account/passkeys/options',
    confirm: '/account/confirm',
};

class HttpError extends Error {
    constructor(status, message) {
        super(message);
        this.status = status;
    }
}

// The CSRF token: <meta name="csrf-token"> on the pages, the form field on the login page.
function csrfToken() {
    return document.querySelector('meta[name="csrf-token"]')?.content
        || document.querySelector('input[name="csrf_token"]')?.value
        || '';
}

async function request(method, url, body) {
    const response = await fetch(url, {
        method,
        credentials: 'same-origin',
        headers: {
            Accept: 'application/json',
            'X-CSRF-Token': csrfToken(),
            ...(body ? { 'Content-Type': 'application/json' } : {}),
        },
        body: body ? JSON.stringify(body) : undefined,
    });
    const data = await response.json().catch(() => ({}));
    if (!response.ok) throw new HttpError(response.status, data?.error ?? '');
    return data;
}

// Passkeys need HTTPS (or localhost) and a browser that has them.
const usable = () => window.isSecureContext && browserSupportsWebAuthn();

// Closed, timed out or replaced by another request: the user knows, no message needed.
const cancelled = (e) => ['NotAllowedError', 'AbortError'].includes(e?.name) || e?.code === 'ERROR_CEREMONY_ABORTED';

function explain(e, rejected) {
    if (e?.code === 'ERROR_AUTHENTICATOR_PREVIOUSLY_REGISTERED' || e?.name === 'InvalidStateError') return 'Auf diesem Gerät gibt es schon einen Passkey für dein Konto.';
    if (!(e instanceof HttpError)) return 'Das hat nicht geklappt. Bitte versuche es noch einmal.';
    if (e.status === 401 || e.status === 403) return 'Die Sitzung ist abgelaufen. Bitte lade die Seite neu.';
    if (e.status === 429) return 'Zu viele Versuche. Bitte warte einen Moment.';
    return e.status === 422 ? (e.message || rejected) : 'Die App hat nicht richtig geantwortet. Bitte versuche es noch einmal.';
}

const stamp = (seconds) => seconds
    ? new Date(seconds * 1000).toLocaleString('de-DE', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' })
    : '';

export function registerPasskeys(Alpine) {
    // Login page: shown only when the app offers passkeys (the options answer) and the browser can.
    Alpine.data('pk95PasskeyLogin', () => ({
        bereit: false,
        busy: false,
        fehler: '',
        async init() {
            if (!usable()) return;
            try {
                await request('GET', PATHS.loginOptions);
                this.bereit = true;
            } catch (e) {
                return;
            }
            this.vorschlagen();
        },
        // the browser offers the passkey in the user name field (conditional UI)
        async vorschlagen() {
            if (!this.bereit || !(await browserSupportsWebAuthnAutofill())) return;
            await this.pruefen(true);
        },
        async anmelden() {
            this.busy = true;
            this.fehler = '';
            const done = await this.pruefen(false);
            if (done) return;
            this.busy = false;
            this.vorschlagen();
        },
        async pruefen(useBrowserAutofill) {
            let answered = false;
            try {
                const { options } = await request('GET', PATHS.loginOptions);
                const credential = await startAuthentication({ optionsJSON: options, useBrowserAutofill });
                answered = true;
                const remember = document.getElementById('remember_me')?.checked ?? false;
                const { redirect } = await request('POST', PATHS.login, { credential, remember });
                window.location.assign(redirect || '/');
                return true;
            } catch (e) {
                // a failed suggestion stays silent until the user picked a passkey
                if (!cancelled(e) && (answered || !useBrowserAutofill)) {
                    this.fehler = explain(e, 'Dieser Passkey gilt hier nicht (mehr). Melde dich mit deinem Passwort an und lege ihn neu an.');
                }
                return false;
            }
        },
    }));

    // /account: the list, adding (name + the browser's dialog) and removing.
    Alpine.data('pk95Passkeys', () => ({
        geladen: false,
        verfuegbar: true,
        grund: '',
        liste: [],
        busy: false,
        fehler: '',
        name: '',
        passwort: '',
        passwortNoetig: false,
        offen: null,
        async init() {
            if (!window.isSecureContext) this.grund = 'Passkeys brauchen eine Adresse mit HTTPS. Öffne die App über ihre Domain.';
            else if (!browserSupportsWebAuthn()) this.grund = 'Dieser Browser unterstützt keine Passkeys.';
            await this.laden();
        },
        async laden() {
            try {
                this.liste = await request('GET', PATHS.list);
            } catch (e) {
                // 404: the app offers no passkeys here (no HTTPS address configured)
                if (e instanceof HttpError && e.status === 404) {
                    this.verfuegbar = false;
                    this.grund = e.message || 'Passkeys sind hier nicht eingerichtet: Die App braucht dafür ihre Adresse mit HTTPS (PK95_UI_URL).';
                } else {
                    this.fehler = explain(e, '');
                }
            }
            this.geladen = true;
        },
        get bereit() {
            return this.verfuegbar && this.grund === '';
        },
        beschreibung(p) {
            return [p.authenticator, p.created_at ? 'angelegt ' + stamp(p.created_at) : '',
                p.last_used_at ? 'zuletzt benutzt ' + stamp(p.last_used_at) : 'noch nicht benutzt'].filter(Boolean).join(' · ');
        },
        hinzufuegen() {
            return this.ausfuehren(async () => {
                const { options } = await request('GET', PATHS.registerOptions);
                const credential = await startRegistration({ optionsJSON: options });
                await request('POST', PATHS.list, { name: this.name.trim(), credential });
                this.name = '';
                return 'Passkey hinzugefügt. Du kannst dich ab jetzt damit anmelden.';
            });
        },
        entfernen(p) {
            this.$store.confirm.ask({
                title: 'Passkey entfernen?',
                text: `Mit „${p.name}“ kannst du dich danach nicht mehr anmelden. Den Eintrag auf deinem Gerät löschst du dort selbst.`,
                button: 'Entfernen',
                ok: () => this.ausfuehren(async () => {
                    await request('DELETE', `${PATHS.list}/${encodeURIComponent(p.id)}`);
                    return 'Passkey entfernt.';
                }),
            });
        },
        // 423: the server wants the password first, then the same action runs again
        async ausfuehren(action) {
            this.busy = true;
            this.fehler = '';
            try {
                const text = await action();
                await this.laden();
                window.dispatchEvent(new CustomEvent('notice', { detail: { kind: 'success', text } }));
            } catch (e) {
                if (e instanceof HttpError && e.status === 423) {
                    this.offen = action;
                    this.passwortNoetig = true;
                    this.$nextTick(() => this.$refs.passwort?.focus());
                } else if (!cancelled(e)) {
                    this.fehler = explain(e, 'Der Passkey ließ sich nicht anlegen. Bitte versuche es noch einmal.');
                }
            } finally {
                this.busy = false;
            }
        },
        async bestaetigen() {
            this.busy = true;
            this.fehler = '';
            try {
                await request('POST', PATHS.confirm, { password: this.passwort });
            } catch (e) {
                this.fehler = explain(e, 'Das Passwort ist falsch.');
                this.busy = false;
                return;
            }
            const action = this.offen;
            this.abbrechen();
            await this.ausfuehren(action);
        },
        abbrechen() {
            this.passwort = '';
            this.passwortNoetig = false;
            this.offen = null;
            this.fehler = '';
        },
    }));
}
