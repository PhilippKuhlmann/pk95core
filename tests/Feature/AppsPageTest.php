<?php

namespace Tests\Feature;

use App\Livewire\Apps\Index;
use App\Livewire\Apps\Show;
use App\Models\InstalledApp;
use App\Services\Apps\AppManager;
use App\Services\Updates\CoreUpdater;
use App\Support\AppLogo;
use Livewire\Livewire;
use Mockery\MockInterface;

/**
 * The Apps page: figures on top, Core as its own card, the installed apps as cards (logo,
 * status, version, update line, icon actions, details folded away) and the rest of the
 * catalog under "Verfügbar". Core's updater is mocked.
 */
class AppsPageTest extends FeatureTestCase
{
    /** @var array<string, mixed> overrides of CoreUpdater::status() */
    private array $core = [];

    protected function setUp(): void
    {
        parent::setUp();
        AppLogo::flush();
        $this->signIn();
        $this->mock(CoreUpdater::class, function (MockInterface $m) {
            $m->shouldReceive('finish')->andReturnNull();
            $m->shouldReceive('status')->andReturnUsing(fn () => $this->core + [
                'version' => '1.0.0', 'docker' => true, 'image' => 'ghcr.io/philippkuhlmann/pk95core:latest', 'revision' => 'abc1234',
                'built' => now(), 'compose' => ['project' => 'pk95'], 'checked_at' => now(), 'last' => null, 'available' => null, 'running' => null,
            ]);
        });
    }

    private function installed(string $id, string $status, ?string $version = '1.0.0', array $extra = []): InstalledApp
    {
        return InstalledApp::factory()->create($extra + ['app_id' => $id, 'status' => $status, 'version' => $version, 'tag' => 'latest',
            'container_id' => str_repeat('ab12', 16),
            'manifest' => ['id' => $id, 'name' => $id, 'version' => (string) $version, 'protocol' => 1, 'menu' => [], 'capabilities' => [], 'events' => []]]);
    }

    /** @return array<string, string> the markup of every card, by app id */
    private function cards(string $html): array
    {
        $cards = [];
        foreach (array_slice(explode('data-app-card="', $html), 1) as $chunk) {
            $cards[strstr($chunk, '"', true)] = $chunk;
        }

        return $cards;
    }

    public function test_page_renders_every_state(): void
    {
        config(['pk95.catalog_dir' => base_path('catalog')]);    // the real catalog: seven apps
        $this->installed('uptime', InstalledApp::RUNNING, extra: ['available_version' => '1.1.0']);
        $this->installed('dns', InstalledApp::STOPPED);
        $this->installed('proxy', InstalledApp::FAILED, extra: ['error' => 'Der Container startet nicht.']);
        $this->installed('ad', InstalledApp::INSTALLING);                       // installed again: an update
        $this->installed('file', InstalledApp::INSTALLING, null, ['container_id' => null]);   // the first activation
        $this->installed('dyndns', InstalledApp::UNHEALTHY, extra: ['step' => 'Sicherung läuft']);
        $this->installed('elsewhere', InstalledApp::RUNNING);                  // no longer in the catalog: not counted

        $this->get(route('apps.index'))->assertOk();
        $html = Livewire::test(Index::class)->html();

        // figures: 6 installed, 1 running, 1 update (uptime; Core is current)
        $figure = function (string $name) use ($html): string {
            $this->assertSame(1, preg_match('#data-figure="'.$name.'".*?leading-none[^"]*">(\d+)</span>#s', $html, $m), $name);

            return $m[1];
        };
        $this->assertSame(['6', '1', '1'], [$figure('installed'), $figure('running'), $figure('updates')]);
        // the labels wrap instead of being cut ("Updates ve…" next to the buttons at ~800 px)
        preg_match_all('#<span class="([^"]*)" data-figure-label>([^<]*)</span>#', $html, $labels);
        $this->assertSame(['installiert', 'laufen', 'Updates verfügbar'], $labels[2]);
        foreach ($labels[1] as $class) {
            $this->assertStringNotContainsString('truncate', $class);
            $this->assertStringContainsString('break-words', $class);
        }
        // figures and buttons: a grid of their own, the buttons beside them only from xl on
        $this->assertStringContainsString('grid grid-cols-1 gap-3 xl:grid-cols-[minmax(0,1fr)_auto]', $html);
        $this->assertStringContainsString('Nach Updates suchen', $html);
        $this->assertStringContainsString('Alle aktualisieren (1)', $html);

        // Core first, then the installed apps, then what is still available
        $this->assertLessThan(strpos($html, 'data-installed-apps'), strpos($html, 'data-core-card'));
        $this->assertLessThan(strpos($html, 'data-available-apps'), strpos($html, 'data-installed-apps'));

        $cards = $this->cards($html);
        $this->assertStringContainsString('data-app-logo="uptime"', $cards['uptime']);
        $this->assertStringContainsString('width="44"', $cards['uptime']);
        $this->assertStringContainsString('Läuft', $cards['uptime']);
        $this->assertStringContainsString('Version 1.0.0', $cards['uptime']);
        $this->assertStringContainsString('Update auf 1.1.0 verfügbar', $cards['uptime']);
        $this->assertStringContainsString('data-update-badge', $cards['uptime']);
        $this->assertStringContainsString('aria-label="Neustart"', $cards['uptime']);
        $this->assertStringContainsString('aria-label="Stoppen"', $cards['uptime']);
        $this->assertStringContainsString(e(route('apps.show', ['installedApp' => 'uptime', 'logs' => 1]).'#logs'), $cards['uptime']);
        $this->assertStringNotContainsString('aria-label="Öffnen"', $cards['uptime'], 'no Core module page in the test setup');

        // the technical part sits folded in "Details": image, tag, short container id, rule, network
        $this->assertMatchesRegularExpression('#x-show="details".*?data-app-details.*?Image.*?>ghcr.io/philippkuhlmann/pk95-uptime</span>.*?Container.*?>ab12ab12ab12<.*?Update-Regel.*?Nur melden.*?Netz.*?pk95 \(intern\)#s', $cards['uptime']);
        $this->assertStringContainsString('aria-label="Details"', $cards['uptime']);

        $this->assertStringContainsString('Gestoppt', $cards['dns']);
        $this->assertStringContainsString('Starten', $cards['dns']);
        $this->assertStringNotContainsString('aria-label="Stoppen"', $cards['dns']);
        $this->assertStringContainsString('Host-Netz des LXC', $cards['dns']);

        $this->assertStringContainsString('Fehler', $cards['proxy']);
        $this->assertStringContainsString('Erneut aktivieren', $cards['proxy']);
        $this->assertStringContainsString('Der Container startet nicht.', $cards['proxy']);

        $this->assertStringContainsString('Wird aktualisiert', $cards['ad']);
        $this->assertStringContainsString('Wird aktiviert', $cards['file']);
        foreach (['ad', 'file'] as $moving) {
            $this->assertStringNotContainsString('aria-label="Neustart"', $cards[$moving], $moving);
            $this->assertStringNotContainsString('Starten', $cards[$moving], $moving);
        }
        $this->assertStringNotContainsString('aria-label="Logs"', $cards['file'], 'no container yet');

        $this->assertStringContainsString('Gestört', $cards['dyndns']);
        $this->assertStringContainsString('Sicherung läuft …', $cards['dyndns']);
        $this->assertStringNotContainsString('data-update-badge', $cards['dyndns']);

        // the rest of the catalog: logo, summary, "Installieren"
        $this->assertStringContainsString('data-app-logo="proxapps"', $cards['proxapps']);
        $this->assertStringContainsString('width="40"', $cards['proxapps']);
        $this->assertStringContainsString('Installieren', $cards['proxapps']);
        $this->assertStringContainsString("activate('proxapps')", $cards['proxapps']);
    }

    public function test_actions_dim_their_area_while_they_run(): void
    {
        $html = Livewire::test(Index::class)->html();
        $this->assertStringContainsString('wire:target="checkAll" data-loading-area', $html, 'the figures');
        // the figures only dim: the button's icon spins, a corner spinner would sit on the third tile
        $this->assertMatchesRegularExpression('/class="loading-area loading-quiet[^"]*"[^>]*wire:target="checkAll"/', $html);
        $this->assertStringContainsString('wire:target="activate" data-loading-area', $html, 'the available apps');

        $this->installed('demo', InstalledApp::RUNNING);
        $this->assertStringContainsString('wire:target="activate, start, stop, restart, updateApp" data-loading-area', Livewire::test(Index::class)->html());
    }

    public function test_open_goes_to_the_first_page_and_logs_open_the_container_log(): void
    {
        $demo = app(AppManager::class)->activate('demo')->refresh();

        $cards = $this->cards(Livewire::test(Index::class)->html());
        $this->assertStringContainsString('aria-label="Öffnen"', $cards['demo']);
        $this->assertStringContainsString('href="'.route('apps.page', [$demo, 'items']).'"', $cards['demo']);

        Livewire::withQueryParams(['logs' => 1])->test(Show::class, ['installedApp' => $demo])
            ->assertSet('showLogs', true)->assertSee('server listening on :8080');
        Livewire::withQueryParams([])->test(Show::class, ['installedApp' => $demo])->assertSet('showLogs', false);
    }

    public function test_core_card_hint_for_manual_updates_only_when_it_applies(): void
    {
        $available = ['digest' => 'sha256:new', 'version' => '1.0.1', 'revision' => 'def5678', 'created' => null];

        // started with compose and current: no hint, no update line
        $html = Livewire::test(Index::class)->html();
        $this->assertStringContainsString('data-app-logo="core"', $html);
        $this->assertStringNotContainsString('data-compose-hint', $html);
        $this->assertStringContainsString('Aktuell, zuletzt geprüft', $html);

        // without compose, nothing to install: still no hint, the start mode is in the details
        $this->core = ['compose' => null];
        $html = Livewire::test(Index::class)->html();
        $this->assertStringNotContainsString('data-compose-hint', $html);
        $this->assertStringContainsString('ohne docker compose, Updates von Hand', $html);

        // without compose and an update: the yellow callout instead of the button
        $this->core = ['compose' => null, 'available' => $available];
        $html = Livewire::test(Index::class)->html();
        $this->assertMatchesRegularExpression('#border-amber-300[^"]*"[^>]*data-compose-hint#', $html);
        $this->assertStringContainsString('docker compose pull &amp;&amp; docker compose up -d', $html);
        $this->assertStringContainsString('Update auf 1.0.1 verfügbar', $html);
        $this->assertStringNotContainsString('updateCore()', $html);

        // with compose and an update: the button, no hint
        $this->core = ['available' => $available];
        $html = Livewire::test(Index::class)->html();
        $this->assertStringNotContainsString('data-compose-hint', $html);
        $this->assertStringContainsString('updateCore()', $html);
        $this->assertStringContainsString('installiert Version 1.0.0 → neu Version 1.0.1', $html);
    }
}
