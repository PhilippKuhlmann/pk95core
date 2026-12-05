<?php

namespace App\Console\Commands;

use Database\Seeders\DemoSeeder;
use Illuminate\Console\Command;
use Symfony\Component\Process\PhpExecutableFinder;
use Symfony\Component\Process\Process;

/**
 * Start Core in demo mode on this machine: no Docker, no Proxmox, no app containers. Docker and
 * every app API are answered by App\Demo\DemoBackend (PK95_DEMO=1); the database is a fresh
 * SQLite file in storage/demo (gitignored), seeded by DemoSeeder on every start, so times look
 * current. Login: DemoSeeder::USERNAME / DemoSeeder::PASSWORD.
 */
class DemoCommand extends Command
{
    protected $signature = 'pk95:demo
        {--host=127.0.0.1 : Adresse, an die der Webserver bindet}
        {--port=18099 : Port des Webservers}
        {--no-serve : Nur Datenbank vorbereiten, keinen Webserver starten}';

    protected $description = 'PK95 Core mit Beispieldaten starten (Demo-Modus, ohne Docker und Apps)';

    public function handle(): int
    {
        if (app()->configurationIsCached()) {
            $this->error('Die Konfiguration ist zwischengespeichert (bootstrap/cache/config.php). Erst "php artisan config:clear" ausführen.');

            return self::FAILURE;
        }

        $host = (string) $this->option('host');
        $port = (int) $this->option('port');
        $env = self::environment(storage_path('demo'), "http://{$host}:{$port}");

        $php = (new PhpExecutableFinder)->find(false) ?: PHP_BINARY;
        $this->components->task('Demo-Datenbank anlegen', fn () => $this->runStep([$php, 'artisan', 'migrate:fresh', '--force', '--seed', '--seeder='.DemoSeeder::class], $env));

        if (! is_file(public_path('build/manifest.json'))) {
            $this->components->task('Oberfläche bauen (npm run build)', fn () => $this->runStep(['npm', 'run', 'build'], $env, 600));
        }

        if ($this->option('no-serve')) {
            return self::SUCCESS;
        }

        $this->newLine();
        $this->components->info("PK95 Core Demo: {$env['APP_URL']}");
        $this->components->twoColumnDetail('Benutzer', DemoSeeder::USERNAME);
        $this->components->twoColumnDetail('Passwort', DemoSeeder::PASSWORD);
        $this->components->twoColumnDetail('Daten', $env['DB_DATABASE']);
        $this->line('  Beenden mit Strg+C');
        $this->newLine();

        $server = new Process(
            [$php, '-S', "{$host}:{$port}", base_path('vendor/laravel/framework/src/Illuminate/Foundation/resources/server.php')],
            public_path(),
            $env + ['PHP_CLI_SERVER_WORKERS' => '4'],
            timeout: null,
        );
        $server->run(fn (string $type, string $out) => $this->output->write($out));

        return $server->getExitCode() ?? self::SUCCESS;
    }

    /**
     * Environment of the demo processes (migrate/seed and the web server). Real environment
     * variables win over .env in Laravel, so these override a developer's .env.
     *
     * @return array<string, string>
     */
    public static function environment(string $dir, string $url): array
    {
        foreach ([$dir, $dir.'/data'] as $path) {
            if (! is_dir($path)) {
                mkdir($path, 0755, true);
            }
        }
        $keyFile = $dir.'/app.key';
        if (! is_file($keyFile)) {
            file_put_contents($keyFile, 'base64:'.base64_encode(random_bytes(32))."\n");
        }
        $database = $dir.'/database.sqlite';
        if (! is_file($database)) {
            touch($database);
        }

        return [
            'PK95_DEMO' => '1',
            'APP_ENV' => 'local',
            'APP_DEBUG' => 'true',
            'APP_KEY' => trim((string) file_get_contents($keyFile)),
            'APP_URL' => $url,
            'DB_CONNECTION' => 'sqlite',
            'DB_URL' => '',
            'DB_DATABASE' => $database,
            'SESSION_DRIVER' => 'database',
            'CACHE_STORE' => 'database',
            // Jobs (restart, update, backup) run at once against the fake Docker - no worker needed.
            'QUEUE_CONNECTION' => 'sync',
            'PK95_DATA_DIR' => $dir.'/data',
            'PK95_HEALTH_TIMEOUT' => '5',
            'PK95_POLL_INTERVAL' => '0.2',
            'PK95_TIMEZONE' => 'Europe/Berlin',
            // the sidebar shows the version: the latest release instead of "dev"
            'PK95_VERSION' => (string) (getenv('PK95_VERSION') ?: self::latestRelease()),
        ];
    }

    /** Latest release tag of this checkout (v1.25.0 → 1.25.0), "dev" without one. */
    private static function latestRelease(): string
    {
        $git = new Process(['git', 'describe', '--tags', '--abbrev=0', '--match', 'v[0-9]*'], base_path());
        $git->run();

        return $git->isSuccessful() ? ltrim(trim($git->getOutput()), 'v') : 'dev';
    }

    /**
     * @param  list<string>  $command
     * @param  array<string, string>  $env
     */
    private function runStep(array $command, array $env, int $timeout = 120): bool
    {
        $process = new Process($command, base_path(), $env, timeout: $timeout);
        $process->run();
        if (! $process->isSuccessful()) {
            $this->newLine();
            $this->error(trim($process->getErrorOutput() ?: $process->getOutput()));

            return false;
        }

        return true;
    }
}
