<?php

namespace App\Demo;

use App\Demo\Apps\AdDemo;
use App\Demo\Apps\DemoApp;
use App\Demo\Apps\DnsDemo;
use App\Demo\Apps\DyndnsDemo;
use App\Demo\Apps\FileDemo;
use App\Demo\Apps\ProxAppsDemo;
use App\Demo\Apps\ProxyDemo;
use App\Demo\Apps\TimeDemo;
use App\Demo\Apps\UptimeDemo;
use App\Services\Catalog\Catalog;
use GuzzleHttp\Promise\PromiseInterface;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;

/**
 * Demo mode (config pk95.demo, env PK95_DEMO=1): every outgoing HTTP request of Core is
 * answered here instead of leaving the machine. Docker (host "docker") by DemoDocker, each
 * app's API by its App\Demo\Apps\* class, anything else (registries, notification services)
 * with an empty 404. Installed in AppServiceProvider::boot, so it covers web requests,
 * Livewire updates, queued jobs and artisan commands alike.
 */
class DemoBackend
{
    /** app id → class answering its API */
    public const APPS = [
        'proxy' => ProxyDemo::class,
        'dns' => DnsDemo::class,
        'dyndns' => DyndnsDemo::class,
        'ad' => AdDemo::class,
        'file' => FileDemo::class,
        'uptime' => UptimeDemo::class,
        'proxapps' => ProxAppsDemo::class,
        'time' => TimeDemo::class,
    ];

    /** @var array<string, DemoApp> */
    private array $apps = [];

    /** @var array<string, string>|null "host:port" → app id */
    private ?array $hosts = null;

    private readonly DemoDocker $docker;

    public function __construct()
    {
        $this->docker = new DemoDocker;
    }

    public static function enabled(): bool
    {
        return (bool) config('pk95.demo');
    }

    /** Route all HTTP requests of this process to the demo backend. */
    public static function install(): void
    {
        $backend = app(self::class);
        Http::fake(fn (Request $request) => $backend->respond($request));
    }

    public function respond(Request $request): PromiseInterface
    {
        $parts = parse_url($request->url());
        $host = (string) ($parts['host'] ?? '');

        if (DemoLock::active() && DemoLock::locksApi($request)) {
            return Http::response(['error' => DemoLock::MESSAGE, 'message' => DemoLock::MESSAGE], 403);
        }
        if ($host === 'docker') {
            return $this->docker->respond($request);
        }
        $appId = $this->appFor($host, (int) ($parts['port'] ?? 80));
        if ($appId !== null && ($app = $this->app($appId)) !== null) {
            return $app->respond($request);
        }

        // registries, notification services, IP lookups: nothing leaves the demo
        return Http::response(['error' => 'Im Demo-Modus nicht verfügbar.'], 404);
    }

    public function app(string $appId): ?DemoApp
    {
        $class = self::APPS[$appId] ?? null;
        if ($class === null || ! class_exists($class)) {
            return null;
        }

        return $this->apps[$appId] ??= new $class;
    }

    private function appFor(string $host, int $port): ?string
    {
        if ($this->hosts === null) {
            $this->hosts = [];
            foreach (app(Catalog::class)->all() as $definition) {
                $url = parse_url($definition->baseUrl());
                $this->hosts[($url['host'] ?? '').':'.($url['port'] ?? 80)] = $definition->id;
            }
        }

        return $this->hosts[$host.':'.$port] ?? null;
    }
}
