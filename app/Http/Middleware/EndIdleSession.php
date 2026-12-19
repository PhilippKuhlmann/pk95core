<?php

namespace App\Http\Middleware;

use App\Support\IdleLogout;
use Closure;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;
use Symfony\Component\HttpFoundation\Response;

/**
 * Ends a session nobody used for too long (Support\IdleLogout). Runs before "auth", which then sends
 * the browser to the login page and back to the same page afterwards.
 */
class EndIdleSession
{
    /** Requests the pages make by themselves, besides Livewire's: they do not count as use. */
    private const BACKGROUND = ['apps.remote-icon', 'logout.idle'];

    public function handle(Request $request, Closure $next): Response
    {
        if (Auth::guard('web')->check()) {
            if (IdleLogout::expired($request)) {
                IdleLogout::end($request);
            } elseif (! $request->hasHeader('X-Livewire') && ! $request->routeIs(...self::BACKGROUND)) {
                IdleLogout::touch($request);
            }
        }

        return $next($request);
    }
}
