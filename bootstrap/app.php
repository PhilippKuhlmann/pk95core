<?php

use App\Http\Middleware\DemoReadOnly;
use App\Http\Middleware\EndIdleSession;
use App\Http\Middleware\SecurityHeaders;
use App\Http\Middleware\TrustProxies;
use App\Models\User;
use Illuminate\Contracts\Auth\Middleware\AuthenticatesRequests;
use Illuminate\Foundation\Application;
use Illuminate\Foundation\Configuration\Exceptions;
use Illuminate\Foundation\Configuration\Middleware;
use Illuminate\Http\Request;
use Illuminate\Routing\Middleware\SubstituteBindings;
use Webauthn\Exception\WebauthnException;

return Application::configure(basePath: dirname(__DIR__))
    ->withRouting(
        web: __DIR__.'/../routes/web.php',
        api: __DIR__.'/../routes/api.php',
        commands: __DIR__.'/../routes/console.php',
        health: '/up',
    )
    ->withMiddleware(function (Middleware $middleware): void {
        // A fresh installation has no account yet: send everybody to the first-run page.
        $middleware->redirectGuestsTo(fn () => User::query()->exists() ? route('login') : route('setup'));
        $middleware->redirectUsersTo('/');
        $middleware->web(append: [SecurityHeaders::class, EndIdleSession::class, DemoReadOnly::class]);
        // after the session, before "auth" lets the request in
        $middleware->prependToPriorityList(before: AuthenticatesRequests::class, prepend: EndIdleSession::class);
        // after the session (toast), before a route looks up its record
        $middleware->prependToPriorityList(before: SubstituteBindings::class, prepend: DemoReadOnly::class);
        // Forwarded headers only from the proxies in TRUSTED_PROXIES (read via config at request time).
        $middleware->replace(Illuminate\Http\Middleware\TrustProxies::class, TrustProxies::class);
    })
    ->withExceptions(function (Exceptions $exceptions): void {
        $exceptions->shouldRenderJsonWhen(
            fn (Request $request) => $request->is('api/*') || $request->expectsJson(),
        );
        // An answer of the browser that does not fit (other address, old challenge) is no server error,
        // and it stays out of the log: no part of a passkey answer is written anywhere.
        $exceptions->dontReport(WebauthnException::class);
        $exceptions->render(fn (WebauthnException $e) => response()->json(['message' => 'Der Passkey wurde nicht angenommen.'], 422));
    })->create();
