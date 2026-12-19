<?php

namespace App\Support;

use App\Demo\DemoBackend;
use Illuminate\Auth\Recaller;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\Cache;

/**
 * Signs a browser out after some time without use (Einstellungen → Anmeldung, "idle_logout_minutes").
 *
 * The session lifetime alone cannot do that: the pages poll, and every poll renews the session. So the
 * time of the last real use is kept apart from the session: opening a page counts, and so does the
 * browser's report of clicks and key presses (resources/js/idle.js → POST /activity); Livewire's own
 * requests never count. It lives in the cache and not in the session, because a poll running at the
 * same time would write an older value back with the rest of the session.
 *
 * A browser with "Angemeldet bleiben" is left alone: its cookie would sign it in again right away.
 */
class IdleLogout
{
    /** Choices in the settings, in minutes; 0 = off. The longest is the session lifetime of the image. */
    public const CHOICES = [15, 30, 60, 120, 240, 480, 720, 0];

    /** Session flag for the login page: signed out by this class, not by the user. */
    public const FLAG = 'idle_logout';

    /** Minutes without use after which this browser is signed out, 0 = never. */
    public static function minutes(Request $request): int
    {
        // the visitors of a demo share one account and everything starts anew every hour
        if (DemoBackend::enabled() || ! Auth::guard('web')->check() || self::remembered($request)) {
            return 0;
        }

        return max(0, (int) Settings::get('idle_logout_minutes'));
    }

    /** Unused for too long? The first request of a session starts the clock. */
    public static function expired(Request $request): bool
    {
        $minutes = self::minutes($request);
        if ($minutes === 0) {
            return false;
        }
        $seen = Cache::get(self::key($request));
        if ($seen === null) {
            self::touch($request);

            return false;
        }

        return now()->getTimestamp() - (int) $seen >= $minutes * 60;
    }

    public static function touch(Request $request): void
    {
        Cache::put(self::key($request), now()->getTimestamp(), now()->addDays(2));
    }

    /** Sign out this browser only: logout() would also end "Angemeldet bleiben" on the user's other devices. */
    public static function end(Request $request): void
    {
        Cache::forget(self::key($request));
        Auth::guard('web')->logoutCurrentDevice();
        $request->session()->invalidate();
        $request->session()->regenerateToken();
        $request->session()->put(self::FLAG, true);
    }

    private static function key(Request $request): string
    {
        return 'last-use:'.hash('sha256', $request->session()->getId());
    }

    /** A valid "Angemeldet bleiben" cookie of the signed-in user (an old one does not count). */
    private static function remembered(Request $request): bool
    {
        $guard = Auth::guard('web');
        $cookie = $request->cookies->get($guard->getRecallerName());
        $user = $guard->user();
        if (! is_string($cookie) || $user === null) {
            return false;
        }
        $recaller = new Recaller($cookie);

        return $recaller->valid()
            && (string) $recaller->id() === (string) $user->getAuthIdentifier()
            && hash_equals((string) $user->getRememberToken(), (string) $recaller->token());
    }
}
