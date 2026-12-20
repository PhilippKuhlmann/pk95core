<?php

// Runs inside PK95 Core 1.43 for the test of the way to 2.0 and back (internal/web/upgrade_test.go):
//   php old.php seed     sample data in every table, sample values only
//   php old.php install  PK95 Uptime as a real container
//   php old.php update   Core's own update, as the button does it
//   php old.php dump     everything 1.43 reads, as JSON, secrets decrypted

use App\Models\AppEvent;
use App\Models\AppLink;
use App\Models\Backup;
use App\Models\InstalledApp;
use App\Models\NotificationChannel;
use App\Models\User;
use App\Services\Apps\AppManager;
use App\Services\Updates\CoreUpdater;
use App\Support\Settings;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\DB;

$root = getenv('PK95_ROOT') ?: '/app';
require $root.'/vendor/autoload.php';
$laravel = require $root.'/bootstrap/app.php';
$laravel->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap();

$out = match ($argv[1] ?? '') {
    'seed' => seed(),
    'install' => install($argv[2] ?? 'uptime'),
    'update' => app(CoreUpdater::class)->start(),
    'dump' => dump_all(),
    default => exit(2),
};
echo json_encode($out, JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES | JSON_THROW_ON_ERROR), "\n";

function seed(): array
{
    $u = User::create(['username' => 'beispiel', 'password' => 'beispiel-passwort-1']);
    $u->setRememberToken(str_repeat('token', 12));
    $u->save();
    $u->setPreference('proxy_log_columns', ['host', 'status']);

    $app = fn (string $id, string $name, array $more) => InstalledApp::create($more + [
        'app_id' => $id, 'tag' => '1.0.0', 'token' => "token-{$id}-äöü", 'version' => '1.0.0', 'update_policy' => 'off', 'auto_backup' => false,
        'manifest' => ['id' => $id, 'name' => $name, 'version' => '1.0.0', 'protocol' => 1, 'icon' => 'cloud', 'capabilities' => ['events'], 'events' => [],
            'menu' => [['key' => 'overview', 'label' => 'Übersicht', 'icon' => 'home']]],
    ]);
    $app('dns', 'PK95 DNS', ['status' => 'failed', 'error' => 'Port 53 ist belegt: „systemd-resolved“', 'available_version' => '1.6.0',
        'update_checked_at' => now(), 'available_build' => ['digest' => 'sha256:'.str_repeat('a', 64), 'version' => '1.6.0', 'revision' => null, 'created' => null]]);
    $app('dyndns', 'PK95 DynDNS', ['status' => 'installing', 'step' => 'Lade Image']); // interrupted by the update

    foreach ([
        ['telegram', ['bot_token' => '123456:'.str_repeat('x', 30), 'chat_id' => '-100123'], null, null],
        ['email', ['host' => 'mail.example.com', 'port' => 587, 'encryption' => 'tls', 'username' => 'core', 'password' => 'geheim-äöü/\\"', 'from' => 'core@example.com', 'to' => 'admin@example.com'], ['uptime', 'core'], ['monitor.*']],
        ['ntfy', ['url' => 'https://ntfy.example.com', 'topic' => 'pk95', 'token' => 'tk_beispiel'], null, ['core.*']],
        ['webhook', ['url' => 'https://hook.example.com/a?b=c&d=ü'], [], []],
    ] as $i => [$type, $config, $apps, $types]) {
        // switched off: nothing of this test goes to a real address
        NotificationChannel::create(['name' => "Kanal {$type}", 'type' => $type, 'config' => $config, 'enabled' => false,
            'min_severity' => ['info', 'warning', 'critical', 'info'][$i], 'apps' => $apps, 'types' => $types,
            'last_success_at' => $i === 0 ? now() : null, 'last_error_at' => $i === 1 ? now() : null, 'last_error' => $i === 1 ? 'Zeitüberschreitung' : null]);
    }

    foreach ([
        'maintenance_time' => '04:15', 'maintenance_last_run' => now()->toDateString(), 'backup_keep' => 5, 'idle_logout_minutes' => 240,
        'proxy_certs_gid' => 2105, 'core_update_policy' => 'patch', 'app_update_policy' => 'minor',
        'automation_base_domain' => 'apps.example.com', 'automation_proxy' => false, 'automation_uptime' => true, 'automation_dns' => false,
        'automation_public_ip' => '198.51.100.24', 'automation_lan_ip' => '192.0.2.10', 'uptime_public_url' => 'https://status.example.com',
        'file_default_ip' => '192.0.2.20', 'time_default_ip' => '192.0.2.30', 'proxy_log_hidden_clients' => ['Uptime-Monitor', 'Ä/B'],
        'update_all_result' => ['at' => now()->toIso8601String(), 'ok' => true, 'title' => 'Alle Updates fertig', 'body' => 'PK95 DNS'],
        'time_dns_records' => [],
    ] as $key => $value) {
        Settings::put($key, $value);
    }

    foreach ([['uptime', 'monitor.down', 'critical', 'nas ist ausgefallen', ['monitor' => 'nas']], ['core', 'core.backup.done', 'info', 'Sicherung „fertig“', null]] as [$id, $type, $severity, $title, $data]) {
        AppEvent::record($id, $type, $severity, $title, 'Text mit Umlauten äöü', $data ?? []);
    }
    AppLink::create(['source_app' => 'proxapps', 'source_id' => 7, 'name' => 'Wiki', 'hostname' => 'wiki', 'domain' => 'wiki.apps.example.com',
        'target' => 'http://192.0.2.51:80', 'proxy_host_id' => 3, 'monitor_ids' => ['wiki-intern', 'wiki'], 'state' => AppLink::ACTIVE,
        'checked_at' => now(), 'dns_record_id' => 12, 'dns_answer' => '192.0.2.10']);
    foreach (['done', 'failed', 'running'] as $i => $status) {
        Backup::create(['app_id' => 'dns', 'reason' => ['manual', 'scheduled', 'update'][$i], 'status' => $status, 'version' => '1.0.0',
            'files' => $status === 'done' ? ['data' => '/opt/pk95/backups/dns/beispiel-data.tar.gz'] : null, 'size' => $i === 0 ? 4711 : 0,
            'error' => $status === 'failed' ? 'Platte voll' : null]);
    }
    InstalledApp::where('app_id', 'dns')->first()->log('Zeile im Protokoll', 'error');

    return ['cookie' => Auth::guard('web')->getRecallerName()];
}

/** Installs an app and waits: the queue worker does the work. */
function install(string $id): array
{
    app(AppManager::class)->activate($id);
    for ($i = 0; $i < 150; $i++) {
        sleep(2);
        $app = InstalledApp::where('app_id', $id)->first();
        if (! $app->isTransitional()) {
            break;
        }
    }

    return ['status' => $app->status, 'error' => $app->error, 'version' => $app->version, 'container' => $app->container_id];
}

function dump_all(): array
{
    $rows = fn ($query) => $query->orderBy('id')->get()->map(fn ($m) => $m->makeVisible($m->getHidden())->toArray())->all();
    $answers = [];
    foreach (InstalledApp::where('status', 'running')->get() as $app) {
        $answers[$app->app_id] = ['healthy' => $app->client()->healthy(), 'manifest' => $app->client()->manifest()->version];
        if ($app->app_id === 'uptime') {
            $answers[$app->app_id]['monitors'] = array_column($app->client()->get('/api/monitors')->json(), 'name');
        }
    }

    return [
        'settings' => Settings::all(),
        'users' => $rows(User::query()),
        'apps' => $rows(InstalledApp::query()),
        'channels' => $rows(NotificationChannel::query()),
        'events' => $rows(AppEvent::query()),
        'links' => $rows(AppLink::query()),
        'backups' => $rows(Backup::query()),
        'logs' => DB::table('app_logs')->orderBy('id')->get()->map(fn ($r) => (array) $r)->all(),
        'passkeys' => DB::table('passkeys')->orderBy('id')->get()->map(fn ($r) => ['credential' => json_decode($r->credential, true)] + (array) $r)->all(),
        'answers' => $answers,
    ];
}
