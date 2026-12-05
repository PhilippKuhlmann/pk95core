<?php

namespace Tests\Feature\Demo;

use App\Services\Dashboard\AppFigures;
use App\Services\Dashboard\Problems;

/**
 * PK95 Uptime in demo mode (App\Demo\Apps\UptimeDemo): every page renders with the sample data.
 */
class UptimeDemoTest extends DemoTestCase
{
    public function test_monitor_list_shows_the_sample_monitors(): void
    {
        $this->renderPage('uptime', 'monitors')
            ->assertSee('13 Monitore · 11 online · 1 offline')
            ->assertSee('Nextcloud (nextcloud.muster.example)')
            ->assertSee('srv-dc01 (LDAP)')
            ->assertSee('drucker-eg')
            ->assertSee('Offline')
            ->assertSee('Warnung')
            ->assertSee('data-bars24h', false)
            ->assertSee('1 Ausfall');
    }

    public function test_monitor_details_and_incidents(): void
    {
        $this->renderPage('uptime', 'monitors')
            ->call('toggle', 'paperless')
            ->assertSee('Letzte Vorfälle')
            ->assertSee('Statuscode 502, erwartet 200-399')
            ->assertSee('behoben nach 4 Minuten')
            ->assertSee('Zertifikat bis');

        $this->renderPage('uptime', 'monitors')
            ->call('toggle', 'drucker-eg')
            ->assertSee('Keine Antwort von 192.168.10.40')
            ->assertSee('läuft noch');

        $this->renderPage('uptime', 'monitors')
            ->call('edit', 'wiki')
            ->assertSet('form.url', 'https://wiki.muster.example/status')
            ->assertSee('Monitor bearbeiten');
    }

    public function test_search_filters_the_list(): void
    {
        $this->renderPage('uptime', 'monitors')
            ->set('search', 'muster.example')
            ->assertSee('Vaultwarden (vault.muster.example)')
            ->assertDontSee('srv-file01 (SMB)');
    }

    public function test_status_pages(): void
    {
        $this->renderPage('uptime', 'status-pages')
            ->assertSee('Muster GmbH – Systemstatus')
            ->assertSee('/status/muster-gmbh')
            ->assertSee('IT intern')
            ->assertSee('5 Monitore');

        $this->renderPage('uptime', 'status-pages')
            ->call('edit', 'sp-muster')
            ->assertSet('form.slug', 'muster-gmbh')
            ->assertSet('form.monitors.vault.publicName', 'Passwort-Tresor');
    }

    public function test_writes_answer_without_errors(): void
    {
        $this->renderPage('uptime', 'monitors')
            ->call('checkNow', 'nextcloud')->assertDispatched('notice', kind: 'success')
            ->call('pause', 'router')->assertDispatched('notice', kind: 'success')
            ->call('create')
            ->set('form.name', 'Webshop')
            ->set('form.url', 'https://shop.muster.example')
            ->call('save')
            ->assertHasNoErrors()
            ->assertSet('editing', null);
    }

    public function test_dashboard_figures_and_problems(): void
    {
        $figures = app(AppFigures::class)->for($this->demoApp('uptime'));

        $this->assertTrue($figures['ok']);
        $this->assertSame(13, $figures['total']);
        $this->assertSame(1, $figures['down']);
        $this->assertSame(1, $figures['warn']);
        $this->assertSame(['drucker-eg'], $figures['downMonitors']);
        $this->assertSame(3, $figures['outages']);
        $this->assertGreaterThan(99.0, $figures['availability']);
        $this->assertSame('drucker-eg', $figures['strips'][0]['name']);

        $texts = array_column(app(Problems::class)->collect(), 'text');
        $this->assertContains('Monitor „drucker-eg“ ist ausgefallen.', $texts);
    }
}
