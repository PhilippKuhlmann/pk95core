<?php

namespace App\Http\Middleware;

use App\Demo\DemoLock;
use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

/** Read-only demo: every web request that could store something is refused (see DemoLock). */
class DemoReadOnly
{
    public function handle(Request $request, Closure $next): Response
    {
        $locked = $request->isMethodSafe()
            ? $request->routeIs(...DemoLock::LOCKED_GETS)
            : ! $request->routeIs(...DemoLock::ROUTES);
        if (! $locked || ! DemoLock::active()) {
            return $next($request);
        }

        return $request->expectsJson()
            ? response()->json(['error' => DemoLock::MESSAGE], 403)
            : back()->with('error', DemoLock::MESSAGE);
    }
}
