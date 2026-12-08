<?php

namespace Tests\Feature\Demo;

use App\Modules\Time\TimeModule;
use App\Services\Dashboard\AppFigures;

/**
 * PK95 Time in demo mode: the time server of Muster GmbH on 192.168.10.13, synced to the PTB,
 * answered by App\Demo\Apps\TimeDemo.
 */
class TimeDemoTest extends DemoTestCase
{
    public function test_the_manifest_announces_every_page(): void
    {
        $menu = array_column($this->demoApp('time')->manifest['menu'], 'key');

        $this->assertSame(array_keys((new TimeModule)->pages()), $menu);
    }

    public function test_the_overview_shows_the_sync_state_and_the_offset_history(): void
    {
        $this->renderPage('time', 'overview')
            ->assertSee('Synchron')->assertSee('ptbtime1.ptb.de')->assertSee('192.168.10.13')->assertSee('2001:db8:4711:10::123')
            ->assertSee('Antwortet')->assertSee('+0,412 ms')->assertSee('data-clock-note', false)
            ->call('setRange', '7d')->assertSet('range', '7d')->assertHasNoErrors();
    }

    public function test_the_sources_page_lists_the_servers_and_tests_an_address(): void
    {
        $this->renderPage('time', 'sources')
            ->assertSee('PTB (amtliche Zeit Deutschlands)')->assertSee('NTP-Pool Deutschland')->assertSee('FRITZ!Box (Reserve)')
            ->assertSee('ptbtime1.ptb.de')->assertSee('198.51.100.17')->assertSee('noch keine Antwort')
            ->call('test', 1)->assertSee('203.0.113.40')
            ->call('edit', 2)->assertSet('editing', '2')->assertHasNoErrors();
    }

    public function test_the_clients_page_lists_the_clients_of_the_window(): void
    {
        $this->renderPage('time', 'clients')
            ->assertSee('pc-empfang.muster.internal')->assertSee('srv-dc01.muster.internal')->assertDontSee('nb-koch.muster.internal');

        $this->renderPage('time', 'clients', ['stunden' => '720'])->assertSee('nb-koch.muster.internal');
        $this->renderPage('time', 'clients', ['suche' => 'drucker'])
            ->assertSee('drucker-eg.muster.internal')->assertDontSee('pc-empfang.muster.internal');
    }

    public function test_the_client_setup_page_shows_the_address_and_the_instructions(): void
    {
        $this->renderPage('time', 'client-setup')
            ->assertSee('zeit.muster.internal')->assertSee('192.168.10.13')->assertSee('w32tm')
            ->assertSee('data-proxmox-warning', false)->assertSee('data-dns', false);
    }

    public function test_the_settings_page_loads_every_section(): void
    {
        $this->renderPage('time', 'settings')
            ->assertSet('loaded', true)->assertSee('192.168.10.13')->assertSet('dnsName', 'zeit.muster.internal')
            ->assertSet('server.allow', "192.168.10.0/24\n2001:db8:4711::/48\nfe80::/10")
            ->call('saveSettings')->assertHasNoErrors();
    }

    public function test_the_dashboard_figures_answer(): void
    {
        $figures = app(AppFigures::class)->for($this->demoApp('time'));

        $this->assertTrue($figures['ok']);
        $this->assertFalse($figures['unconfigured']);
        $this->assertSame('synced', $figures['sync']);
        $this->assertSame('192.168.10.13', $figures['ipv4']);
        $this->assertSame(3, $figures['sources']);
        $this->assertSame(2, $figures['reachable']);
        $this->assertGreaterThan(10, $figures['clients']);
        $this->assertSame([], $figures['warnings']);
    }
}
