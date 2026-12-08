<?php

use App\Http\Controllers\Auth\SetupController;
use App\Http\Support\Format;
use App\Jobs\AppOperation;
use App\Models\AppLink;
use App\Models\InstalledApp;
use App\Modules\Time\TimeDns;
use App\Services\Apps\AppManager;
use App\Services\Automation\Linker;
use App\Services\Docker\DockerClient;
use App\Services\Updates\AutoUpdates;
use App\Services\Updates\CoreUpdater;
use App\Services\Updates\UpdateAll;
use App\Services\Updates\UpdateService;
use App\Support\Settings;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\Schedule;

// Keep the stored app status in line with the containers (crash, manual docker stop, …).
Schedule::command('pk95:sync')->everyMinute()->withoutOverlapping();
// New images in the registry; the maintenance window runs backups and automatic updates.
Schedule::command('pk95:check-updates')->everySixHours()->withoutOverlapping();
Schedule::command('pk95:maintenance')->everyMinute()->withoutOverlapping();
// Proxy hosts waiting for DNS are switched on once the domain points here.
Schedule::command('pk95:links')->everyTenMinutes()->withoutOverlapping();

Artisan::command('pk95:check-updates', function (UpdateService $updates, CoreUpdater $core) {
    try {
        $found = $core->container() !== null ? $core->check() : null;
        $this->line('core: '.($found ? 'Update verfügbar ('.CoreUpdater::describe($found).')' : 'aktuell'));
    } catch (Throwable $e) {
        $this->warn("core: {$e->getMessage()}");
    }
    foreach (InstalledApp::query()->get() as $app) {
        try {
            $found = $updates->check($app);
            $this->line("{$app->app_id}: ".($found ? "Update verfügbar ({$found})" : 'aktuell'));
        } catch (Throwable $e) {
            $app->update(['update_checked_at' => now()]);
            $this->warn("{$app->app_id}: {$e->getMessage()}");
        }
    }
})->purpose('Registry nach neuen Versionen der Apps fragen');

// Once a day at the maintenance time: automatic updates (with their own backup) per the
// policies of the apps and of Core, otherwise the scheduled backup.
// The time is local (display timezone); due within the hour from it on, so a time the clocks
// skip in spring still runs and a missed minute (Core restarting) does not cost the day.
Artisan::command('pk95:maintenance {--force : Unabhängig von der Uhrzeit ausführen}', function (AutoUpdates $auto, UpdateAll $all) {
    $local = now(Format::timezone());
    $today = $local->toDateString();
    [$hour, $minute] = array_map('intval', explode(':', (string) Settings::get('maintenance_time')) + [0, 0]);
    $since = $local->hour * 60 + $local->minute - ($hour * 60 + $minute);
    $due = $since >= 0 && $since < 60 && Settings::get('maintenance_last_run') !== $today;
    if (! $due && ! $this->option('force')) {
        return 0;
    }
    Settings::put('maintenance_last_run', $today);

    // Automatic updates per policy (apps only when the new version fits the Core module), Core
    // last: UpdateAll starts it once no app operation waits or runs (pk95:sync ticks the run).
    $plan = $auto->plan();
    $apps = collect($plan['apps'])->where('planned', true)->pluck('app')->values();
    $core = (bool) ($plan['core']['planned'] ?? false);
    $updating = [];
    if ($apps->isNotEmpty() || $core) {
        try {
            $all->start($apps, $core, automatic: true);
            $updating = $apps->pluck('app_id')->all();
            foreach ($apps as $app) {
                $this->line("{$app->app_id}: Update eingeplant");
            }
            if ($core) {
                $this->line('core: Update eingeplant (nach den Apps)');
            }
        } catch (Throwable $e) {
            $this->warn("Automatische Updates übersprungen: {$e->getMessage()}");
        }
    }
    foreach (collect($plan['apps'])->where('planned', false) as $row) {
        $this->line("{$row['app']->app_id}: kein automatisches Update ({$row['reason']})");
    }
    if ($plan['core'] !== null && ! $core) {
        $this->line("core: kein automatisches Update ({$plan['core']['reason']})");
    }

    // the scheduled backup for the others (an update backs up by itself)
    foreach (InstalledApp::query()->whereIn('status', [InstalledApp::RUNNING, InstalledApp::UNHEALTHY, InstalledApp::STOPPED])->get() as $app) {
        if (! in_array($app->app_id, $updating, true) && $app->auto_backup && $app->definition()?->volumes) {
            AppOperation::backup($app->app_id, 'scheduled');
            $this->line("{$app->app_id}: Sicherung eingeplant");
        }
    }

    return 0;
})->purpose('Wartungsfenster: geplante Sicherungen und automatische Updates');

Artisan::command('pk95:links', function (Linker $linker) {
    foreach (AppLink::query()->where('state', AppLink::PENDING_DNS)->get() as $link) {
        $linker->recheck($link);
        $this->line("{$link->domain}: {$link->fresh()->state}");
    }
    $dns = $linker->syncDns();
    $time = TimeDns::syncAndRecord();
    if ($time['changed'] !== []) {
        $this->line('PK95 Time in PK95 DNS: '.implode(', ', $time['changed']));
    }
    if ($dns['changed'] || $dns['open']) {
        $this->line("Lokale DNS-Einträge: {$dns['changed']} angelegt oder angepasst".($dns['open'] ? ', offen: '.implode(', ', $dns['open']) : ''));
    }
})->purpose('Automatisch angelegte Proxy-Hosts einschalten, sobald DNS passt, und lokale DNS-Einträge nachholen (auch PK95 Time)');

// Docker entrypoint: while no account exists, create (or re-print) the one-time code the
// first-run page asks for; once an account exists, remove a left-over code file.
Artisan::command('pk95:setup-token', function () {
    $token = SetupController::ensureToken();
    if ($token !== null) {
        $this->line('==> Einrichtungscode: '.$token);
    }
})->purpose('Einrichtungscode für die Ersteinrichtung erzeugen');

// Docker entrypoint: an activation or removal that was running when the container stopped
// will never finish - mark it as failed so it can be retried.
Artisan::command('pk95:recover', function () {
    $stuck = InstalledApp::query()->whereIn('status', [InstalledApp::INSTALLING, InstalledApp::REMOVING])->get();
    foreach ($stuck as $app) {
        $app->update(['status' => InstalledApp::FAILED, 'error' => 'Unterbrochen durch einen Neustart von Core.']);
        $app->log('Unterbrochen durch einen Neustart von Core.', 'error');
    }
    $this->line("==> {$stuck->count()} unterbrochene Vorgänge zurückgesetzt");
})->purpose('Unterbrochene App-Vorgänge als fehlgeschlagen markieren');

Artisan::command('pk95:sync', function (AppManager $manager, DockerClient $docker, CoreUpdater $core) {
    if (! $docker->available()) {
        $this->warn('Docker ist nicht erreichbar.');

        return 1;
    }
    // A self update of Core that has ended: record its outcome (runs in the new Core).
    if ($result = $core->finish()) {
        $this->line("core: Update {$result}");
    }
    foreach (InstalledApp::query()->get() as $app) {
        try {
            $manager->refresh($app);
        } catch (Throwable $e) {
            $this->warn("{$app->app_id}: {$e->getMessage()}");
        }
    }
    // "Alle aktualisieren": Core's own update once the app jobs are done, then the summary.
    if ($step = app(UpdateAll::class)->tick()) {
        $this->line('Alle aktualisieren: '.($step === 'core' ? 'Core-Update gestartet' : 'abgeschlossen'));
    }

    return 0;
})->purpose('Status aller Apps mit Docker abgleichen');
