<?php

namespace Database\Seeders;

use App\Demo\DemoBackend;
use App\Models\AppEvent;
use App\Models\AppLink;
use App\Models\AppLog;
use App\Models\Backup;
use App\Models\InstalledApp;
use App\Models\NotificationChannel;
use App\Models\User;
use App\Modules\Proxy\AccessLog;
use App\Services\Automation\Linker;
use App\Support\Settings;
use Illuminate\Database\Seeder;
use Illuminate\Support\Carbon;
use Illuminate\Support\Str;
use Random\Engine\Mt19937;
use Random\Randomizer;

/**
 * Sample installation for demo mode (php artisan pk95:demo): the demo account, every app with a
 * Core module running (manifests from App\Demo\Apps\*), events, notification channels and app
 * logs. Everything is made up (Muster GmbH); times are relative to now, so the demo looks
 * current whenever it is started.
 */
class DemoSeeder extends Seeder
{
    public const USERNAME = 'demo';

    public const PASSWORD = 'pk95-demo-2026';

    /** app id → newer version offered (only used when newer than the demo manifest's) */
    private const UPDATES = [
        'proxy' => '1.10.2',
        'uptime' => '1.3.0',
        'file' => '1.1.2',
    ];

    public function run(): void
    {
        User::query()->updateOrCreate(['username' => self::USERNAME], ['password' => self::PASSWORD]);

        $backend = app(DemoBackend::class);
        foreach (array_keys(DemoBackend::APPS) as $i => $appId) {
            $manifest = $backend->app($appId)?->manifest();
            if ($manifest === null) {
                continue;
            }
            $available = self::UPDATES[$appId] ?? null;
            $app = InstalledApp::query()->updateOrCreate(['app_id' => $appId], [
                'status' => InstalledApp::RUNNING,
                'tag' => 'latest',
                'container_id' => substr(hash('sha256', 'pk95-'.$appId), 0, 12),
                'token' => Str::random(48),
                'manifest' => $manifest,
                'version' => $manifest['version'],
                'last_seen_at' => now(),
                'update_policy' => $appId === 'proxy' ? 'patch' : 'notify',
                'image_id' => 'sha256:'.hash('sha256', 'ghcr.io/philippkuhlmann/pk95-'.$appId.':latest'),
                'available_version' => $available !== null && version_compare($available, $manifest['version'], '>') ? $available : null,
                'update_checked_at' => now()->subMinutes(40),
            ]);
            $app->forceFill(['created_at' => now()->subDays(60 - $i * 6)->setTime(9, 12 + $i)])->save();
            $this->logs($app);
            $this->backups($app);
        }

        $this->settings();
        $this->links();
        $this->channels();
        $this->events();
    }

    private function settings(): void
    {
        foreach ([
            'automation_base_domain' => 'muster.example',
            'automation_public_ip' => '198.51.100.24',
            'automation_lan_ip' => '192.168.10.5',
            'uptime_public_url' => 'https://status.muster.example',
            'file_default_ip' => '192.168.10.12',
            'time_default_ip' => '192.168.10.13',
            'maintenance_last_run' => now()->toDateString(),
            // Proxy → Zugriffe hides the polling of PK95 Uptime (ProxyDemo's client "Uptime-Monitor")
            AccessLog::HIDDEN_SETTING => ['Uptime-Monitor'],
        ] as $key => $value) {
            Settings::put($key, $value);
        }
    }

    /**
     * What Core's automation made for the ProxApps deployments (ids 1-5 in ProxAppsDemo): proxy
     * hosts 1-5 in ProxyDemo, monitors in UptimeDemo, local DNS records in DnsDemo.
     */
    private function links(): void
    {
        if (AppLink::query()->exists()) {
            return;
        }
        $deployments = [
            1 => ['Nextcloud', 'nextcloud', '192.168.10.51', 'nextcloud', 40],
            2 => ['Vaultwarden', 'vaultwarden', '192.168.10.52', 'vault', 33],
            3 => ['Gitea', 'gitea', '192.168.10.53', 'git', 21],
            4 => ['BookStack', 'bookstack', '192.168.10.54', 'wiki', 12],
            5 => ['Paperless-ngx', 'paperless', '192.168.10.55', 'paperless', 1],
        ];
        foreach ($deployments as $id => [$name, $hostname, $ip, $sub, $days]) {
            AppLink::query()->create([
                'source_app' => 'proxapps', 'source_id' => $id, 'name' => $name, 'hostname' => $hostname,
                'domain' => $sub.'.muster.example', 'target' => 'http://'.$ip.':80', 'proxy_host_id' => $id,
                'monitor_ids' => [$sub], 'state' => AppLink::ACTIVE, 'dns_record_id' => 100 + $id, 'dns_answer' => '192.168.10.5',
                'checked_at' => now()->subMinutes(7),
            ])->forceFill(['created_at' => now()->subDays($days)])->save();
        }
        AppLink::query()->create([
            'source_app' => Linker::STATUS_SOURCE, 'source_id' => 1, 'name' => 'Statusseiten', 'hostname' => 'PK95 Uptime',
            'domain' => 'status.muster.example', 'target' => 'http://192.168.10.5:3002', 'proxy_host_id' => 6,
            'monitor_ids' => ['status'], 'state' => AppLink::ACTIVE, 'dns_record_id' => 106, 'dns_answer' => '192.168.10.5',
            'checked_at' => now()->subMinutes(7),
        ]);
    }

    /** Nightly backups of the last days (files are not written - restore is faked anyway). */
    private function backups(InstalledApp $app): void
    {
        if (Backup::query()->where('app_id', $app->app_id)->exists()) {
            return;
        }
        $rng = new Randomizer(new Mt19937(crc32('backup '.$app->app_id)));
        $base = $rng->getInt(8, 120) * 1024 * 1024;
        foreach (range(6, 0) as $daysAgo) {
            $at = now()->subDays($daysAgo)->setTime(2, 30 + $rng->getInt(0, 9));
            if ($at->isFuture()) {
                continue;
            }
            $reason = $app->app_id === 'dns' && $daysAgo === 3 ? 'update' : 'scheduled';
            Backup::query()->create([
                'app_id' => $app->app_id, 'reason' => $reason, 'status' => 'done', 'version' => $app->version,
                'files' => ['data' => config('pk95.data_dir')."/backups/{$app->app_id}/{$at->format('Ymd-His')}-data.tar.gz"],
                'size' => (int) ($base * (1 + (6 - $daysAgo) * 0.01)),
            ])->forceFill(['created_at' => $at, 'updated_at' => $at->copy()->addMinutes(1)])->save();
        }
    }

    private function logs(InstalledApp $app): void
    {
        if (AppLog::query()->where('app_id', $app->app_id)->exists()) {
            return;
        }
        $name = $app->displayName();
        $lines = [
            [26 * 24 * 60, 'info', "Image ghcr.io/philippkuhlmann/pk95-{$app->app_id}:latest geladen"],
            [26 * 24 * 60 - 1, 'info', 'Container angelegt und gestartet'],
            [26 * 24 * 60 - 2, 'info', "{$name} ist bereit (Version {$app->version})"],
            [3 * 24 * 60 + 210, 'info', 'Sicherung erstellt (planmäßig)'],
            [2 * 24 * 60 + 210, 'info', 'Sicherung erstellt (planmäßig)'],
            [24 * 60 + 210, 'info', 'Sicherung erstellt (planmäßig)'],
            [210, 'info', 'Sicherung erstellt (planmäßig)'],
        ];
        foreach ($lines as [$minutes, $level, $message]) {
            AppLog::query()->create(['app_id' => $app->app_id, 'level' => $level, 'message' => $message])
                ->forceFill(['created_at' => now()->subMinutes($minutes)])->save();
        }
    }

    private function channels(): void
    {
        if (NotificationChannel::query()->exists()) {
            return;
        }
        $channels = [
            ['name' => 'IT-Bereitschaft (Telegram)', 'type' => 'telegram', 'config' => ['bot_token' => 'demo', 'chat_id' => '-1001234567890'],
                'min_severity' => 'warning', 'apps' => null, 'types' => null, 'last_success_at' => now()->subHours(5)],
            ['name' => 'it@muster.example', 'type' => 'email', 'config' => ['to' => 'it@muster.example'],
                'min_severity' => 'critical', 'apps' => null, 'types' => null, 'last_success_at' => now()->subDays(2)],
            ['name' => 'ntfy Updates', 'type' => 'ntfy', 'config' => ['url' => 'https://ntfy.sh', 'topic' => 'muster-pk95'],
                'min_severity' => 'info', 'apps' => null, 'types' => ['core.update.*'], 'last_success_at' => now()->subDays(1)],
        ];
        foreach ($channels as $channel) {
            NotificationChannel::query()->create($channel + ['enabled' => true]);
        }
    }

    private function events(): void
    {
        if (AppEvent::query()->exists()) {
            return;
        }
        // [minutes ago, app, type, severity, title, body]
        $events = [
            [12, 'uptime', 'monitor.down', 'warning', 'drucker-eg ist nicht erreichbar', 'Ping 192.168.10.40: Zeitüberschreitung nach 3 Versuchen'],
            [38, 'proxy', 'security.ban', 'info', '203.0.113.77 für 1 Stunde gesperrt', '24 fehlgeschlagene Anmeldungen an vault.muster.example'],
            [95, 'dns', 'blocklist.updated', 'info', 'Sperrlisten aktualisiert', '4 Listen, 186.240 Domains'],
            [190, 'core', 'core.update.available', 'info', 'Für PK95 Proxy gibt es Version 1.10.2', null],
            [210, 'core', 'core.backup.done', 'info', 'Planmäßige Sicherung aller Apps abgeschlossen', '8 Apps gesichert, 418 MB'],
            [6 * 60, 'uptime', 'monitor.up', 'info', 'paperless.muster.example ist wieder erreichbar', 'Ausfall dauerte 4 Minuten'],
            [6 * 60 + 4, 'uptime', 'monitor.down', 'critical', 'paperless.muster.example ist ausgefallen', 'HTTP 502 Bad Gateway'],
            [9 * 60, 'ad', 'user.locked', 'warning', 'Konto j.weber gesperrt', 'Zu viele falsche Kennwörter von NB-WEBER'],
            [14 * 60, 'proxy', 'certificate.renewed', 'info', 'Zertifikat für nextcloud.muster.example erneuert', 'Let\'s Encrypt, gültig bis '.now()->addDays(89)->format('d.m.Y')],
            [20 * 60, 'dyndns', 'record.updated', 'info', 'home.muster.example zeigt auf 198.51.100.24', 'Neue IPv4-Adresse vom Router gemeldet'],
            [26 * 60, 'proxapps', 'deployment.done', 'info', 'Paperless-ngx bereitgestellt', 'LXC 205 auf pve2, 192.168.10.55'],
            [27 * 60, 'core', 'core.link.active', 'info', 'Paperless-ngx ist unter https://paperless.muster.example erreichbar', 'Proxy-Host, Monitor und DNS-Eintrag angelegt'],
            [2 * 24 * 60, 'file', 'share.created', 'info', 'Freigabe „Buchhaltung“ angelegt', 'Zugriff: Gruppe Buchhaltung'],
            [3 * 24 * 60, 'core', 'core.update.done', 'info', 'PK95 DNS wurde aktualisiert', '1.4.0 → 1.5.0'],
            [4 * 24 * 60, 'uptime', 'certificate.expiring', 'warning', 'Zertifikat von wiki.muster.example läuft in 12 Tagen ab', null],
            [5 * 24 * 60, 'ad', 'gpo.changed', 'info', 'Gruppenrichtlinie „Laufwerke Vertrieb“ geändert', null],
            [5 * 24 * 60 + 2 * 60 + 50, 'time', 'time.synced', 'info', 'Zeitserver wieder synchron', 'Referenz ptbtime1.ptb.de (Stratum 1), Abweichung 0,4 ms nach 21 Minuten'],
            [5 * 24 * 60 + 3 * 60 + 11, 'time', 'time.unsynced', 'critical', 'Zeitserver nicht synchron', 'Keine Zeitquelle erreichbar. Der Server antwortet aus der eigenen Uhr (Stratum 10).'],
        ];
        foreach ($events as [$minutes, $appId, $type, $severity, $title, $body]) {
            AppEvent::query()->create([
                'app_id' => $appId, 'type' => $type, 'severity' => $severity, 'title' => $title, 'body' => $body,
                'occurred_at' => Carbon::now()->subMinutes($minutes),
            ]);
        }
    }
}
