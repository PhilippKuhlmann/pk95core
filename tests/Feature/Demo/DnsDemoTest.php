<?php

namespace Tests\Feature\Demo;

use App\Modules\Dns\DnsModule;
use App\Services\Dashboard\AppFigures;
use App\Services\Dashboard\Problems;

/**
 * PK95 DNS in demo mode: every page renders with the demo data, without a failed app call.
 */
class DnsDemoTest extends DemoTestCase
{
    public function test_every_page_renders(): void
    {
        $keys = [...array_keys((new DnsModule)->pages()), ...array_keys((new DnsModule)->subPages())];
        foreach ($keys as $key) {
            $this->renderPage('dns', $key);
        }
        $this->assertContains('countries', $keys);
    }

    public function test_overview_shows_rich_statistics_in_every_range(): void
    {
        $this->renderPage('dns', 'overview')
            ->assertSee('Schutz aktiv')
            ->assertSee('PK95 DNS 1.4.0')
            ->assertSee('outlook.office365.com')
            ->assertSee('self.events.data.microsoft.com')
            ->assertSee('mac-becker.fritz.box')
            ->assertSee('PC-EMPFANG')
            ->assertSee('Häufigste Länder blockiert')
            ->assertSee('Land blockiert')
            ->assertSee('https://dns.quad9.net/dns-query');

        foreach ([168, 720] as $hours) {
            $this->renderPage('dns', 'overview', ['hours' => $hours])->assertSee('Anfragen im Zeitverlauf')->assertSee('nb-schmidt.fritz.box');
        }
    }

    public function test_query_log_and_its_filters(): void
    {
        $this->renderPage('dns', 'log')->assertSee('Mehr laden')->assertSee('fritz.box');
        $this->renderPage('dns', 'log', ['status' => 'blocked'])->assertSee('Blockiert')->assertSee('0.0.0.0');
        $this->renderPage('dns', 'log', ['status' => 'country'])->assertSee('Länderfilter');
        $this->renderPage('dns', 'log', ['client' => '192.168.10.101'])->assertSee('nb-schmidt.fritz.box')->assertDontSee('pc-technik1.fritz.box');
        $this->renderPage('dns', 'log', ['search' => 'nextcloud.muster.example'])->assertSee('Eigener Eintrag')->assertSee('192.168.10.5');
        $this->renderPage('dns', 'log', ['status' => 'rewritten'])->assertSee('Eigener Eintrag');
        $this->renderPage('dns', 'log', ['status' => 'failed'])->assertSee('Abgelehnt');
    }

    public function test_query_log_is_stable_and_pages(): void
    {
        $page = $this->renderPage('dns', 'log');
        $first = $page->get('rows');
        $this->assertCount(50, $first);
        $page->call('more');
        $rows = $page->get('rows');
        $this->assertCount(100, $rows);
        $this->assertLessThan($first[49]['id'], $rows[50]['id']);
    }

    public function test_lists_rules_records_services_clients_settings(): void
    {
        $this->renderPage('dns', 'lists')->assertSee('HaGeZi Multi Normal')->assertSee('248.316')->assertSee('HaGeZi Allowlist Referral')
            ->call('create', 'block')->assertSee('StevenBlack Unified Hosts');
        $rules = $this->renderPage('dns', 'rules')->assertSee('12 Regeln aktiv');
        $this->assertStringContainsString('Thomas Becker', $rules->get('text'));
        $rules
            ->set('check.name', 'googleads.g.doubleclick.net')->call('runCheck')->assertSee('AdGuard DNS filter')
            ->set('check.name', 'nextcloud.muster.example')->call('runCheck')->assertSee('Eigener Eintrag')
            ->call('save')->assertHasNoErrors();
        $this->renderPage('dns', 'records')->assertSee('muster.internal')->assertSee('von Core')
            ->assertSeeHtml('ad.<wbr>muster.<wbr>example')->assertSeeHtml('1:<wbr>5300');
        $this->renderPage('dns', 'records', ['zone' => '1'])->assertSee('drucker-og.muster.internal')->assertDontSee('vault.muster.example');
        $this->renderPage('dns', 'records', ['zone' => '0'])->assertSee('vault.muster.example');
        $this->renderPage('dns', 'records', ['type' => 'CNAME'])->assertSee('drucker.muster.internal');
        $this->renderPage('dns', 'services')->assertSee('TikTok')->assertSee('KI-Dienste')->assertSee('8 Dienste ausgewählt')
            ->call('save')->assertHasNoErrors();
        $this->renderPage('dns', 'clients')->assertSee('PC-EMPFANG')->assertSee('Proxmox-Hosts')->assertSee('drucker-eg.fritz.box')
            ->call('edit', 1)->assertSee('Client bearbeiten');
        $this->renderPage('dns', 'settings')->assertSee('https://cloudflare-dns.com/dns-query')
            ->call('test')->assertCount('testResults', 4)->assertSee(' ms')
            ->call('save', 'upstreams')->assertHasNoErrors();
    }

    public function test_countries_page(): void
    {
        $this->renderPage('dns', 'countries')->assertSee('Deutschland')->assertSee('China')->assertSee('blockiert')
            ->call('save')->assertHasNoErrors();
        $this->renderPage('dns', 'countries', ['hours' => 168, 'geblockt' => '1'])->assertSee('Russland');
    }

    public function test_dashboard_figures(): void
    {
        $app = $this->demoApp('dns');
        $figures = app(AppFigures::class)->for($app);

        $this->assertTrue($figures['ok']);
        $this->assertGreaterThan(5000, $figures['queries']);
        $this->assertGreaterThanOrEqual(12, $figures['blockedPct']);
        $this->assertLessThanOrEqual(18, $figures['blockedPct']);
        $this->assertCount(24, $figures['series']);
        $this->assertNotEmpty($figures['countries']['rows']);
        $this->assertTrue($figures['countries']['split']);

        $problems = collect(app(Problems::class)->collect())->pluck('text')->filter(fn ($t) => str_contains($t, 'PK95 DNS'));
        $this->assertSame([], $problems->values()->all());
    }
}
