<?php

namespace App\Demo;

use App\Livewire\AppMenu;
use App\Livewire\Apps;
use App\Livewire\Automation;
use App\Livewire\Events;
use App\Livewire\Notifications;
use App\Modules\Time\ClientSetup;
use App\Modules\Uptime\StatusPages;
use Illuminate\Http\Client\Request;
use Livewire\Component;

use function Livewire\on;

/**
 * The demo is read-only: visitors share one account, so nobody may change what the next one sees.
 * Locked unless allowed here, in four places:
 *   - web routes (Http\Middleware\DemoReadOnly): every request that is not a GET,
 *   - actions of Core's own pages (App\Livewire): every method missing in ACTIONS,
 *   - writes to the app APIs (DemoBackend): every path missing in API_WRITES,
 *   - Support\Settings::put(), whoever calls it.
 * Console commands (seeder, scheduler) are never locked.
 */
class DemoLock
{
    public const MESSAGE = 'In der Demo nicht möglich.';

    /** Web routes besides GET: signing in and out, and Livewire (its actions are checked one by one). */
    public const ROUTES = ['login.store', 'logout', 'default-livewire.update'];

    /** GET routes that only start something locked. */
    public const LOCKED_GETS = ['passkey.registration-options'];

    /** Actions of Core's pages that store nothing: open and close forms, load more, refresh. */
    public const ACTIONS = [
        AppMenu::class => ['refreshMenu'],
        Apps\Index::class => ['poll'],
        Apps\Show::class => ['poll'],
        Automation\Index::class => ['loadLanIp'],
        Events\Index::class => ['more'],
        Notifications\Index::class => ['create', 'edit', 'cancel'],
    ];

    /** Actions of module pages that store something in Core before or without asking the app. */
    public const MODULE_ACTIONS = [
        ClientSetup::class => ['syncDns', 'adoptDns'],
        StatusPages::class => ['savePublicUrl', 'setupPublic'],
    ];

    /** POSTs to the app APIs that only show a made-up result (the ProxApps bridge keeps no state). */
    private const API_WRITES = '#^(/api/bridge/[a-z-]+|/api/(sources|upstreams|monitors|settings/fritzbox|accounts/\d+)/test|/api/ip/detect)$#';

    /** Whether the running request comes from a visitor of a read-only demo. */
    public static function active(): bool
    {
        return DemoBackend::enabled()
            && ! config('pk95.demo_writable')
            && (! app()->runningInConsole() || app()->runningUnitTests());
    }

    public static function install(): void
    {
        on('call', function (Component $component, string $method, $params, $context, callable $returnEarly) {
            if (static::active() && static::locksAction($component, $method)) {
                static::notice($component);
                $returnEarly();
            }
        });
        // Settings::put() in the middle of an action
        on('exception', function ($component, $e, callable $stopPropagation) {
            if ($e instanceof DemoLocked && $component instanceof Component) {
                static::notice($component);
                $stopPropagation();
            }
        });
    }

    /** For actions that run on a property change: true (with the notice) when the demo refuses it. */
    public static function refuses(Component $component): bool
    {
        if (! static::active()) {
            return false;
        }
        static::notice($component);

        return true;
    }

    public static function locksAction(Component $component, string $method): bool
    {
        // $refresh, $set, __dispatch, __lazyLoad: Livewire's own, they run no action by themselves
        if (str_starts_with($method, '$') || str_starts_with($method, '__')) {
            return false;
        }
        if (str_starts_with($component::class, 'App\\Livewire\\')) {
            return ! in_array($method, self::ACTIONS[$component::class] ?? [], true);
        }

        return in_array($method, self::MODULE_ACTIONS[$component::class] ?? [], true);
    }

    public static function locksApi(Request $request): bool
    {
        if (in_array(strtoupper($request->method()), ['GET', 'HEAD'], true)) {
            return false;
        }
        $path = (string) parse_url($request->url(), PHP_URL_PATH);

        return strtoupper($request->method()) !== 'POST' || preg_match(self::API_WRITES, $path) !== 1;
    }

    private static function notice(Component $component): void
    {
        $component->dispatch('notice', kind: 'error', text: self::MESSAGE);
    }
}
