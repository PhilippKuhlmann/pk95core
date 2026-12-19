/*
 * Signing out after some time without use (app/Support/IdleLogout.php). <body data-idle> holds the
 * minutes, 0 = off. Clicks, key presses, scrolling by wheel and touches count as use; the server hears
 * of them at most once a minute. The tabs share the time of the last use, so working in one keeps the
 * others signed in. The server decides for itself as well, this only acts without waiting for a request.
 */
const KEY = 'pk95-last-use';
const REPORT_EVERY = 60 * 1000;

let lastReport = Date.now(); // the page was just opened, which counts on the server
let trailing = null;
let leaving = false;

const limit = () => Number(document.body?.dataset.idle ?? 0) * 60 * 1000;

let ownLastUse = Date.now();
function lastUse() {
    try {
        return Math.max(ownLastUse, Number(localStorage.getItem(KEY)) || 0);
    } catch {
        return ownLastUse; // storage blocked: every tab counts for itself
    }
}
function setLastUse() {
    ownLastUse = Date.now();
    try {
        localStorage.setItem(KEY, String(ownLastUse));
    } catch { /* see above */ }
}

const post = (url) => fetch(url, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { Accept: 'application/json', 'X-CSRF-TOKEN': document.querySelector('meta[name="csrf-token"]')?.content ?? '' },
});

function report() {
    trailing = null;
    lastReport = Date.now();
    post('/activity').catch(() => {}); // Core not reachable: the next use reports again
}

async function leave() {
    if (leaving) return;
    leaving = true;
    try {
        await post('/logout/idle');
        // signed out: the reload leads to the login page and, after signing in, back here
        window.location.reload();
    } catch {
        leaving = false; // Core not reachable: the next check tries again
    }
}

const expired = () => limit() > 0 && Date.now() - lastUse() >= limit();
function check() {
    if (expired()) leave();
}

function used(e) {
    if (!e.isTrusted || limit() === 0 || leaving) return;
    if (expired()) { // the first touch after the computer slept comes before any timer
        leave();
        return;
    }
    setLastUse();
    const wait = lastReport + REPORT_EVERY - Date.now();
    if (wait <= 0) report();
    else trailing ??= setTimeout(report, wait);
}

export function watchIdle() {
    if (limit() === 0 && document.body?.dataset.idle === undefined) return; // login page
    setLastUse();
    for (const type of ['pointerdown', 'keydown', 'wheel', 'touchstart']) {
        window.addEventListener(type, used, { capture: true, passive: true });
    }
    setInterval(check, 15 * 1000);
    document.addEventListener('visibilitychange', () => document.hidden || check());
    window.addEventListener('pageshow', check);
    document.addEventListener('livewire:navigated', () => limit() > 0 && setLastUse());

    document.addEventListener('livewire:init', () => {
        // Another tab (or the server) ended the session first: go to the login page instead of
        // Livewire's question whether to reload.
        window.Livewire.interceptRequest(({ onError }) => {
            onError(({ response, preventDefault }) => {
                if (!leaving && !(limit() > 0 && Date.now() - lastUse() >= limit() - 2 * REPORT_EVERY)) return;
                if (![401, 419].includes(response?.status)) return;
                preventDefault();
                window.location.reload();
            });
        });
        // the settings page saved another time
        window.Livewire.on('idle-changed', ({ minutes }) => {
            document.body.dataset.idle = minutes;
        });
    });
}
