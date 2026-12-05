<?php

namespace Tests\Feature\Demo;

use App\Modules\Dyndns\DyndnsModule;
use App\Services\Dashboard\AppFigures;

/**
 * PK95 DynDNS in demo mode: the office line of Muster GmbH with its names at Cloudflare, deSEC
 * and DuckDNS, answered by App\Demo\Apps\DyndnsDemo.
 */
class DyndnsDemoTest extends DemoTestCase
{
    public function test_the_manifest_announces_every_page(): void
    {
        $menu = array_column($this->demoApp('dyndns')->manifest['menu'], 'key');

        $this->assertSame(array_keys((new DyndnsModule)->pages()), $menu);
    }

    public function test_the_overview_shows_the_addresses_and_the_last_changes(): void
    {
        $this->renderPage('dyndns', 'overview')
            ->assertSee('198.51.100.24')->assertSee('2001:db8:4711:10:be24:11ff:fe4a:1c05')->assertSee('2001:db8:4711:10::/64')
            ->assertSee('Quelle: FRITZ!Box')->assertSee('von 6 aktuell')->assertSee('1 Ausgeschaltet')
            ->assertSee('home.muster.example')->assertDontSee('data-warnings', false)
            ->call('detect')->assertSee('Antworten der Quellen')->assertSee('Webdienst api.ipify.org')->assertSee('Schnittstelle eth0');
    }

    public function test_the_entries_page_lists_the_names_and_filters(): void
    {
        $this->renderPage('dyndns', 'entries')
            ->assertSee('home.muster.example')->assertSee('vpn.muster.example')->assertSee('nas.muster.example')->assertSee('pk95.muster.example')
            ->assertSee('muster-gmbh.dedyn.io')->assertSee('2001:db8:4711:10:5054:ff:fe3c:a160')->assertSee('Cloudflare (muster.example)');

        $this->renderPage('dyndns', 'entries', ['state' => 'disabled'])
            ->assertSee('muster-vpn.duckdns.org')->assertDontSee('home.muster.example');

        $this->renderPage('dyndns', 'entries', ['konto' => '2'])
            ->assertSee('muster-gmbh.dedyn.io')->assertDontSee('vpn.muster.example');
    }

    public function test_an_entry_opens_with_the_address_preview(): void
    {
        $this->renderPage('dyndns', 'entries')
            ->call('edit', 3)->assertHasNoErrors()->assertSet('form.hostname', 'nas.muster.example')->assertSet('form.ipv6_mode', 'prefix')
            ->assertSee('2001:db8:4711:10:211:32ff:fe7b:4c20');
    }

    public function test_the_accounts_page_lists_the_accounts(): void
    {
        $this->renderPage('dyndns', 'accounts')
            ->assertSee('Cloudflare (muster.example)')->assertSee('deSEC Ausweichname')->assertSee('DuckDNS (alt)')
            ->call('test', 1, 'Cloudflare (muster.example)')->assertSee('Token gültig, 1 Zone sichtbar (muster.example).')
            ->call('edit', 2)->assertSet('editing', '2')->assertSet('secretSet.token', true);
    }

    public function test_the_history_pages_and_filters(): void
    {
        $page = $this->renderPage('dyndns', 'history')
            ->assertSee('Neue IPv4-Adresse.')->assertSee('198.51.100.24')->assertSee('Aktualisiert.');
        $this->assertCount(50, $page->get('rows'));
        $this->assertGreaterThan(0, $page->get('nextBefore'));
        $page->call('more');
        $this->assertGreaterThan(50, count($page->get('rows')));

        $this->renderPage('dyndns', 'history', ['ergebnis' => 'error'])
            ->assertSee('Störung beim Anbieter (HTTP 502).')->assertDontSee('Neue IPv4-Adresse.');
        $this->renderPage('dyndns', 'history', ['eintrag' => '3', 'art' => 'update'])
            ->assertSee('Unverändert (der Anbieter hatte die Adresse schon).');
    }

    public function test_the_settings_page_shows_sources_and_the_fritzbox(): void
    {
        $this->renderPage('dyndns', 'settings')
            ->assertSet('loaded', true)->assertSet('s.fritzbox.mode', 'tr064')->assertSet('s.ipv4_sources', ['fritzbox', 'http'])
            ->assertSee('Automatisch (Standardroute: eth0)')->assertSee('2001:db8:4711:10:be24:11ff:fe4a:1c05/64')
            ->call('testFritzbox')->assertSet('fritzResult.ok', true)
            ->call('save', 'check')->assertHasNoErrors()->assertSet('s.check_interval_minutes', '5');
    }

    public function test_the_dashboard_figures_answer(): void
    {
        $figures = app(AppFigures::class)->for($this->demoApp('dyndns'));

        $this->assertTrue($figures['ok']);
        $this->assertSame('198.51.100.24', $figures['ipv4']);
        $this->assertSame(6, $figures['entries']);
        $this->assertSame(5, $figures['entriesOk']);
        $this->assertSame(0, $figures['entryProblems']);
        $this->assertSame(3, $figures['accounts']);
        $this->assertSame(0, $figures['updatesFailed']);
        $this->assertSame([], $figures['warnings']);
    }
}
