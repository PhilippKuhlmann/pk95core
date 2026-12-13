/*
 * The script of the standalone interfaces (ui-kit/dist/pk95.js): Alpine plus the shared PK95
 * behaviour (theme toggle, tooltips, confirm dialog, form dialogs, toasts, combobox) and the
 * passkey sign-in and list (passkeys.js).
 *
 * An app registers its own Alpine components on "alpine:init" in a script loaded BEFORE this
 * one, and talks to its server with pk95.api() (sends the CSRF token of <meta name="csrf-token">).
 */
import Alpine from 'alpinejs';
import './standalone.css';
import { copyToClipboard, initThemeToggle, registerPk95, tooltip } from './pk95.js';
import { registerPasskeys } from './passkeys.js';

/** A toast at the bottom right: kind "success" (hides after 4 s) or "error" (stays). */
function notice(kind, text) {
    window.dispatchEvent(new CustomEvent('notice', { detail: { kind, text } }));
}

/**
 * fetch() for the app's own API: JSON in and out, same-origin cookies, the CSRF token of
 * <meta name="csrf-token"> as X-CSRF-Token. Resolves with the parsed body; rejects with an Error
 * whose message is the server's "error"/"message" field (or the HTTP status), and whose
 * "status" is the HTTP status (401 sends the browser to the login page).
 */
async function api(path, { method = 'GET', body, headers = {} } = {}) {
    const token = document.querySelector('meta[name="csrf-token"]')?.content;
    const response = await fetch(path, {
        method,
        credentials: 'same-origin',
        headers: {
            Accept: 'application/json',
            ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
            ...(token ? { 'X-CSRF-Token': token } : {}),
            ...headers,
        },
        body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    const text = await response.text();
    let data = null;
    try { data = text ? JSON.parse(text) : null; } catch (e) { data = text; }
    if (response.status === 401 && document.body.dataset.loginUrl) {
        window.location.href = document.body.dataset.loginUrl;
    }
    if (!response.ok) {
        const message = (data && typeof data === 'object' && (data.error || data.message)) || `Fehler ${response.status}`;
        const error = new Error(message);
        error.status = response.status;
        error.data = data;
        throw error;
    }
    return data;
}

window.pk95 = { api, notice, copy: copyToClipboard, tooltip };

document.addEventListener('alpine:init', () => {
    registerPk95(Alpine);
    registerPasskeys(Alpine);
});
document.addEventListener('DOMContentLoaded', initThemeToggle);

window.Alpine = Alpine;
// after the document is parsed, so the app's own scripts (loaded before) have registered
if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', () => Alpine.start());
} else {
    Alpine.start();
}
