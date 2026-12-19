<?php

use App\Modules\Ad\AdModule;
use App\Modules\Dns\DnsModule;
use App\Modules\Dyndns\DyndnsModule;
use App\Modules\File\FileModule;
use App\Modules\ProxApps\ProxAppsModule;
use App\Modules\Proxy\ProxyModule;
use App\Modules\Time\TimeModule;
use App\Modules\Uptime\UptimeModule;

return [

    /*
    | Demo mode (PK95_DEMO=1, started by "php artisan pk95:demo"): Docker and every app API are
    | answered by App\Demo\DemoBackend with sample data, no request leaves Core. Never set in
    | production. 1, true, yes and on count as on.
    */
    'demo' => filter_var(env('PK95_DEMO', false), FILTER_VALIDATE_BOOL),

    // The demo is read-only for visitors (App\Demo\DemoLock). PK95_DEMO_WRITABLE=1 lifts that for
    // local development only, never on a public demo.
    'demo_writable' => filter_var(env('PK95_DEMO_WRITABLE', false), FILTER_VALIDATE_BOOL),

    // Release version baked into the image (Dockerfile ARG VERSION): 1.2.3, "main" or "dev".
    'version' => env('PK95_VERSION', 'dev'),

    /*
    | Timezone for everything shown to the user and handed to the apps as TZ. Times are
    | stored in UTC (app.timezone) and only converted for display (App\Http\Support\Format).
    | docker-compose.yml sets TZ; PK95_TIMEZONE overrides it.
    */
    'timezone' => env('PK95_TIMEZONE') ?: (env('TZ') ?: 'Europe/Berlin'),

    /*
    | App protocol versions this Core speaks (see docs/app-protocol.md).
    */
    'protocols' => [1],

    /*
    | Directory holding the app catalog (catalog/<id>.yaml).
    */
    'catalog_dir' => env('PK95_CATALOG', base_path('catalog')),

    /*
    | Data root inside the LXC. It is mounted into the Core container under the SAME path,
    | so host paths Core hands to Docker (backups, bind mounts) are valid on both sides.
    */
    'data_dir' => env('PK95_DATA_DIR', '/opt/pk95'),

    /*
    | Host folders an app may bind (catalog "binds") lie below this root only, so a catalog
    | entry cannot hand an arbitrary host path to a container. Docker creates missing ones.
    */
    'bind_root' => env('PK95_BIND_ROOT', '/srv/pk95'),

    /*
    | Settings a catalog env value may take ("{setting:key|default}") with their validation:
    | an invalid value falls back to the default (a wrong gid would keep PK95 Proxy from starting).
    */
    'setting_rules' => [
        'proxy_certs_gid' => ['required', 'integer', 'between:1000,65534'],
        // an invalid address would only be a wrong suggestion; empty = the app probes one
        'file_default_ip' => ['required', 'ipv4'],
        'time_default_ip' => ['required', 'ipv4'],
    ],

    /*
    | Docker Engine API over the mounted unix socket.
    */
    'docker' => [
        'socket' => env('PK95_DOCKER_SOCKET', '/var/run/docker.sock'),
        'api_version' => env('PK95_DOCKER_API', 'v1.44'),
        // Pulling a large image can take a while on a slow uplink.
        'pull_timeout' => (int) env('PK95_PULL_TIMEOUT', 900),
    ],

    /*
    | Bridge network shared by Core and all bridge-mode apps. Apps reach Core at core_url,
    | Core reaches an app at http://pk95-<id>:<port>.
    */
    'network' => env('PK95_NETWORK', 'pk95'),
    'core_url' => env('PK95_CORE_URL', 'http://pk95core:8080'),

    /*
    | Apps with network_mode "host" are reached through the Docker host (the LXC):
    | the Core container maps host.docker.internal to the host gateway (docker-compose.yml).
    */
    'host_address' => env('PK95_HOST_ADDRESS', 'host.docker.internal'),
    // ...and they reach Core through its published port on the LXC (docker-compose.yml: 8080).
    'host_core_url' => env('PK95_HOST_CORE_URL', 'http://127.0.0.1:8080'),

    /*
    | Core updating itself: Core cannot replace its own container, so a short-lived helper
    | container with the docker CLI runs "docker compose pull/up" for the compose project Core
    | was started from, checks /up of the new Core and goes back to the old image otherwise.
    | core_container is the fallback name when the hostname does not identify the container.
    */
    'core_container' => env('PK95_CORE_CONTAINER', 'pk95core'),
    'updater_image' => env('PK95_UPDATER_IMAGE', 'docker:28-cli'),

    /*
    | Container and volume names: <prefix><app id>.
    */
    'container_prefix' => 'pk95-',

    /*
    | Seconds to wait for /core/health after starting an app, and between polls.
    */
    'health_timeout' => (int) env('PK95_HEALTH_TIMEOUT', 120),
    'poll_interval' => (float) env('PK95_POLL_INTERVAL', 2),

    /*
    | Timeout (seconds) for Core → app API calls.
    */
    'app_timeout' => (int) env('PK95_APP_TIMEOUT', 10),

    /*
    | Core modules: app id from the catalog → module class (App\Modules\Module).
    | A module renders the pages of one app inside Core.
    */
    'modules' => [
        'uptime' => UptimeModule::class,
        'proxapps' => ProxAppsModule::class,
        'proxy' => ProxyModule::class,
        'dns' => DnsModule::class,
        'ad' => AdModule::class,
        'file' => FileModule::class,
        'dyndns' => DyndnsModule::class,
        'time' => TimeModule::class,
    ],

    /*
    | Defaults for the settings stored in the "settings" table.
    */
    'defaults' => [
        // Daily maintenance window (HH:MM): scheduled backups and automatic updates.
        'maintenance_time' => '03:30',
        'maintenance_last_run' => '',
        // Update policies (Einstellungen → Updates): Core itself (notify, patch, minor, all; never
        // a new major version) and the policy a newly installed app starts with.
        'core_update_policy' => 'notify',
        'app_update_policy' => 'notify',
        // Minutes without use until a browser is signed out, 0 = never (Support\IdleLogout).
        'idle_logout_minutes' => 60,
        // Backups kept per app (older ones are deleted; failed ones do not count).
        'backup_keep' => 7,
        // Automation: a deployed app (ProxApps) gets a proxy host <subdomain>.<base domain>
        // and monitors in PK95 Uptime. Public IP empty = determined from the outside.
        'automation_base_domain' => '',
        'automation_proxy' => true,
        'automation_uptime' => true,
        'automation_public_ip' => '',
        // Local DNS record in PK95 DNS for a deployed app's domain: answer = LAN IP of the
        // proxy (the LXC). Empty = detected by a helper container in the host network.
        'automation_dns' => true,
        'automation_lan_ip' => '',
        // Base address of PK95 Uptime's public status pages (<address>/status/<slug>): Core's links
        // and a PK95 Proxy host for its domain (Uptime itself does not get it). Empty = not set up.
        // Normally saved on the status pages page; the env only gives the starting value.
        'uptime_public_url' => (string) env('PK95_UPTIME_PUBLIC_URL', ''),
        // Group id PK95 Proxy gives its exported certificates (/srv/pk95/certs on the LXC):
        // members of that group on the host (e.g. the SFTP user certsync) may read them.
        'proxy_certs_gid' => 2001,
        // PK95 File: the server address its setup wizard suggests (catalog env PK95FILE_DEFAULT_IP).
        // Taken from Core's .env (next to docker-compose.yml): a LAN address belongs to the
        // installation, never to a repository. Empty = the app suggests a free one itself.
        'file_default_ip' => (string) env('PK95FILE_DEFAULT_IP', ''),
        // PK95 Time: the NTP server address its network wizard suggests (catalog env
        // PK95TIME_DEFAULT_IP), the same way. Empty = the app suggests a free one itself.
        'time_default_ip' => (string) env('PK95TIME_DEFAULT_IP', ''),
    ],

    /*
    | Small image for backup/restore helper containers (needs sh + tar).
    */
    'helper_image' => env('PK95_HELPER_IMAGE', 'alpine:3.21'),
];
