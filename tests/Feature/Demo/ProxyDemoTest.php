<?php

namespace Tests\Feature\Demo;

use App\Modules\Proxy\ProxyModule;
use App\Services\Apps\AppRegistry;
use App\Services\Dashboard\AppFigures;
use App\Services\Dashboard\Problems;
use Livewire\Features\SupportTesting\Testable;
use Livewire\Livewire;

/**
 * PK95 Proxy in demo mode (App\Demo\Apps\ProxyDemo): every page renders with the sample data.
 */
class ProxyDemoTest extends DemoTestCase
{
    /**
     * Pages whose own static text says "nicht erreichbar" (security: geo blocking and port 80,
     * error pages: the group "Dienst nicht erreichbar"); not a failed call. On them only the App
     * client's own error ("App nicht erreichbar") counts.
     */
    private const STATIC_UNREACHABLE = ['security', 'error-pages'];

    protected function renderPage(string $appId, string $key, array $query = []): Testable
    {
        if (! in_array($key, self::STATIC_UNREACHABLE, true)) {
            return parent::renderPage($appId, $key, $query);
        }
        $app = $this->demoApp($appId);
        $component = app(AppRegistry::class)->page($app, $key);
        $test = Livewire::withQueryParams($query)->test($component, ['installedApp' => $app, 'pageQuery' => []])->assertOk();
        foreach ([...array_diff(self::FAILURES, ['nicht erreichbar']), 'App nicht erreichbar'] as $failure) {
            $test->assertDontSee($failure);
        }

        return $test;
    }

    public function test_every_menu_page_renders(): void
    {
        foreach (array_keys((new ProxyModule)->pages()) as $key) {
            $this->renderPage('proxy', $key);
        }
    }

    public function test_overview_shows_traffic_for_every_range(): void
    {
        foreach (['1h', '24h', '7d', '30d'] as $range) {
            $this->renderPage('proxy', 'overview', ['range' => $range])
                ->assertSee('nextcloud.muster-gmbh.de')
                ->assertSee('Uptime-Monitor')
                ->assertSee('DE');
        }

        $this->renderPage('proxy', 'overview', ['range' => '24h', 'host' => 'paperless.muster-gmbh.de', 'hide_bots' => '1'])
            ->assertSee('paperless.muster-gmbh.de')
            ->assertSee('/api/documents/');
    }

    public function test_access_log_and_filters(): void
    {
        $this->renderPage('proxy', 'log')
            ->assertSee('muster-gmbh.de')
            ->assertSee('192.168.10.');

        $this->renderPage('proxy', 'log', ['host' => 'vault.muster-gmbh.de'])
            ->assertSee('vault.muster-gmbh.de')
            ->assertDontSee('wiki.muster-gmbh.de/');

        $this->renderPage('proxy', 'log', ['status' => '4xx'])->assertSee('404');
        $this->renderPage('proxy', 'log', ['country' => 'DE', 'hide_bots' => '1'])->assertSee('DE');
    }

    public function test_hosts(): void
    {
        $this->renderPage('proxy', 'hosts')
            ->assertSee('nextcloud.muster-gmbh.de')
            ->assertSee('192.168.10.51')
            ->assertSee('home.muster-gmbh.de')
            ->assertSee('cloud.muster-gmbh.de')
            ->assertSee('crm.muster-gmbh.de');

        $this->renderPage('proxy', 'hosts', ['q' => 'wiki'])
            ->assertSee('wiki.muster-gmbh.de')
            ->assertDontSee('vault.muster-gmbh.de');
    }

    public function test_views_and_visitors(): void
    {
        $this->renderPage('proxy', 'views')
            ->assertSee('nextcloud.muster-gmbh.de')
            ->assertSee('wiki.muster-gmbh.de');

        $this->renderPage('proxy', 'views', ['days' => '30', 'metric' => 'visitors'])
            ->assertSee('status.muster-gmbh.de');

        $this->renderPage('proxy', 'views')
            ->call('showVisitors', 'wiki.muster-gmbh.de', now()->subDay()->format('Y-m-d'))
            ->assertSee('192.168.10.');
    }

    public function test_health_streams_access_lists_certificates(): void
    {
        $this->renderPage('proxy', 'health')
            ->assertSee('paperless.muster-gmbh.de')
            ->assertSee('192.168.10.55');

        $this->renderPage('proxy', 'streams')
            ->assertSee('Gitea SSH')
            ->assertSee('Nextcloud Talk (TURN)')
            ->assertSee('Fernwartung Buchhaltung');

        $this->renderPage('proxy', 'access-lists')
            ->assertSee('IT-Admins')
            ->assertSee('Buchhaltung')
            ->assertSee('192.168.10.0/24');

        $this->renderPage('proxy', 'certificates')
            ->assertSee('nextcloud.muster-gmbh.de')
            ->assertSee('Firmen-CA intern')
            ->assertSee('pve1.muster-gmbh.de');
    }

    public function test_security(): void
    {
        $this->renderPage('proxy', 'security')
            ->assertSee('203.0.113.77')
            ->assertSee('vault.muster-gmbh.de');
    }

    public function test_web_firewall_tabs(): void
    {
        $this->renderPage('proxy', 'waf')
            ->assertSee('949110')
            ->assertSee('4.25.0');

        $this->renderPage('proxy', 'waf', ['tab' => 'uebersicht', 'days' => '30'])->assertSee('930130');

        $this->renderPage('proxy', 'waf', ['tab' => 'protokoll', 'days' => '7'])
            ->assertSee('muster-gmbh.de')
            ->assertSee('203.0.113.');

        $this->renderPage('proxy', 'waf', ['tab' => 'protokoll', 'days' => '7', 'action' => 'block', 'host' => '1'])
            ->assertSee('nextcloud.muster-gmbh.de');

        $this->renderPage('proxy', 'waf', ['tab' => 'ausnahmen'])
            ->assertSee('Volltextsuche in Paperless')
            ->assertSee('BookStack-Editor speichert HTML');

        $this->renderPage('proxy', 'waf', ['tab' => 'einstellungen'])
            ->assertSee('Zentrale Einstellungen')
            ->assertSee('Modus für neue Hosts')
            ->assertSet('settings.bypass_cidrs', '10.8.0.0/24');
    }

    public function test_error_pages_updates_settings(): void
    {
        $this->renderPage('proxy', 'error-pages')
            ->assertSet('pages.unavailable.title', 'Dienst kurz nicht verfügbar')
            ->call('preview', 'unavailable')
            ->assertNotSet('previewHtml', null);

        $this->renderPage('proxy', 'updates')
            ->assertSee('v2.11.4')
            ->assertSee('4.25.0');

        $this->renderPage('proxy', 'settings')
            ->assertSet('acmeEmail', 'it@muster-gmbh.de')
            ->assertSee('Gespeicherte Zugriffe')
            ->assertSee('Läuft');
    }

    public function test_dashboard_figures_and_the_expiring_wiki_certificate(): void
    {
        $app = $this->demoApp('proxy');
        $figures = app(AppFigures::class)->for($app);
        $this->assertTrue($figures['ok']);

        $this->assertGreaterThan(20000, $figures['requests']);
        $this->assertSame(8, $figures['bans']);
        $this->assertNotNull($figures['waf']);
        $this->assertGreaterThan(0, $figures['waf']['hits']);

        $proxyTexts = array_filter(array_column(app(Problems::class)->collect(), 'text'),
            fn (string $text) => str_contains($text, 'Proxy') || str_contains($text, 'muster-gmbh.de'));
        // the one Proxy problem, matching the certificate warning of the Uptime demo
        $this->assertSame(['Zertifikat für wiki.muster-gmbh.de läuft in 8 Tagen ab.'], array_values($proxyTexts));
    }
}
