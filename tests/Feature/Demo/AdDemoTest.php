<?php

namespace Tests\Feature\Demo;

use App\Demo\Apps\AdDemo;
use App\Modules\Ad\AdModule;
use App\Modules\File\DomainJoin;
use App\Services\Apps\Manifest;
use App\Services\Dashboard\AppFigures;

/**
 * PK95 AD in demo mode: the domain ad.muster.example of Muster GmbH with its staff, groups,
 * computers, OUs, Group Policies, AD DNS and NETLOGON scripts, answered by App\Demo\Apps\AdDemo.
 */
class AdDemoTest extends DemoTestCase
{
    public function test_the_manifest_announces_every_page(): void
    {
        $app = $this->demoApp('ad');

        $this->assertSame(array_keys((new AdModule)->pages()), array_column($app->manifest['menu'], 'key'));
        $this->assertTrue((new AdModule)->supports(Manifest::fromArray($app->manifest)));
    }

    public function test_the_domain_page_shows_the_domain_the_clock_and_the_policy(): void
    {
        $this->renderPage('ad', 'domain')
            ->assertSee('ad.muster.example')->assertSee('srv-dc01.ad.muster.example')->assertSee('192.168.10.10')->assertSee('NetBIOS MUSTER')
            ->assertSee('33 Benutzer')->assertSee('13 Computer')->assertSee('12 Gruppenrichtlinien')
            ->assertSee('synchron mit de.pool.ntp.org')->assertSee('ptbtime1.ptb.de')->assertSee('Ohne Fehler')
            ->assertDontSee('data-ntp-warning', false)->assertDontSee('data-idmap-warning', false)
            ->assertSet('policy.min_length', 10)->assertSet('policy.lockout_threshold', 5)->assertSet('servers', ['de.pool.ntp.org', 'ptbtime1.ptb.de'])
            ->call('savePolicy')->assertHasNoErrors()->assertSet('policy.min_length', 10)
            ->call('saveServers')->assertHasNoErrors()->assertSet('servers', ['de.pool.ntp.org', 'ptbtime1.ptb.de']);
    }

    public function test_the_users_page_lists_the_staff_and_filters(): void
    {
        $this->renderPage('ad', 'users')
            ->assertSee('Anna Schmidt')->assertSee('Jonas Weber')->assertSee('Lea Fischer')->assertSee('Thomas Becker')->assertSee('Julia Schäfer')
            ->assertSee('Felix Neumann')->assertSee('Administrator')->assertSee('Scanner Drucker EG')->assertDontSee('krbtgt');

        $this->renderPage('ad', 'users', ['q' => 'weber'])->assertSee('Jonas Weber')->assertDontSee('Anna Schmidt');
        $this->renderPage('ad', 'users', ['ou' => AdDemo::ouId('Benutzer')])->assertSee('Sabine Wagner')->assertDontSee('Built-in account for guest access');
    }

    public function test_a_user_opens_with_groups_and_details(): void
    {
        $id = AdDemo::userId('j.weber');
        $page = $this->renderPage('ad', 'users')->call('edit', $id)->assertHasNoErrors()
            ->assertSet('editing', $id)->assertSet('form.username', 'j.weber')->assertSet('form.group_ids', [AdDemo::groupId('Vertrieb')])
            ->assertSee(AdDemo::DOMAIN_SID.'-1114');
        $this->assertTrue($page->get('details')['locked']);

        $page->call('unlock', $id)->assertHasNoErrors();
    }

    public function test_the_groups_page_and_a_group(): void
    {
        $this->renderPage('ad', 'groups')
            ->assertSee('Alle Mitarbeiter')->assertSee('Geschäftsführung')->assertSee('IT-Admins')->assertSee('Domain Admins')->assertSee('Remote Desktop Users');

        $this->renderPage('ad', 'groups', ['ou' => AdDemo::ouId('Gruppen')])->assertSee('Buchhaltung')->assertDontSee('Enterprise Admins');
        $this->renderPage('ad', 'groups', ['scope' => 'universal'])->assertSee('Enterprise Admins')->assertDontSee('Vertrieb');

        $this->renderPage('ad', 'groups')->call('edit', AdDemo::groupId('Vertrieb'))->assertHasNoErrors()
            ->assertSet('form.name', 'Vertrieb')->assertSee('Sabine Wagner')->assertSee('Jonas Weber');
        $all = $this->renderPage('ad', 'groups')->call('edit', AdDemo::groupId('Alle Mitarbeiter'))->assertHasNoErrors();
        $this->assertCount(29, $all->get('details')['effective_users']);
    }

    public function test_the_computers_page_and_a_computer(): void
    {
        $this->renderPage('ad', 'computers')
            ->assertSee('PC-EMPFANG')->assertSee('PC-BUCHHALTUNG2')->assertSee('NB-WEBER')->assertSee('MAC-BECKER')->assertSee('SRV-DC01')->assertSee('SRV-FILE01')
            ->assertSee('Windows 11 Pro');

        $this->renderPage('ad', 'computers', ['ou' => AdDemo::ouId('Computer')])->assertSee('NB-KOCH')->assertSee('PC-TECHNIK1')->assertDontSee('SRV-FILE01');

        $id = AdDemo::computerId('NB-WEBER');
        $this->renderPage('ad', 'computers')->call('edit', $id)->assertHasNoErrors()->assertSet('editing', $id)
            ->assertSet('form.ou_id', AdDemo::ouId('Computer/Notebooks'))->assertSee('nb-weber.ad.muster.example');
    }

    public function test_the_ou_tree_and_the_inheritance_of_an_ou(): void
    {
        $this->renderPage('ad', 'ous')
            ->assertSee('Benutzer')->assertSee('Arbeitsplätze')->assertSee('Notebooks')->assertSee('Gruppen')->assertSee('Server')->assertSee('Domain Controllers')
            ->call('inheritance', AdDemo::ouId('Computer/Notebooks'))
            ->assertSee('Energie Notebooks')->assertSee('Basisschutz Clients')->assertSee('Kennwortrichtlinie')->assertSee('Default Domain Policy')
            ->call('edit', AdDemo::ouId('Server'))->assertSet('form.block_inheritance', true);
    }

    public function test_the_gpo_page_and_the_settings_of_its_policies(): void
    {
        $page = $this->renderPage('ad', 'gpo')
            ->assertSee('Laufwerke Vertrieb')->assertSee('Drucker EG')->assertSee('Kennwortrichtlinie')->assertSee('Basisschutz Clients')->assertSee('Default Domain Policy');

        $page->call('openSettings', AdDemo::gpoId('Laufwerke Vertrieb'))->assertHasNoErrors()->assertSet('settingsTab', 'user')
            ->assertSee('\\\\srv-file01\\Vertrieb')->assertSee('Preislisten')->assertSee('Mitglieder von Vertrieb');
        $page->call('openSettings', AdDemo::gpoId('Drucker EG'))->assertSee('\\\\srv-file01\\Drucker-EG')->assertSee('Alle außer Mitgliedern von Technik');
        $page->call('openSettings', AdDemo::gpoId('Desktop und Verknüpfungen'))->assertSee('https://wiki.muster.example')->assertSee('Passwort-Tresor');
        $page->call('openSettings', AdDemo::gpoId('Basisschutz Clients'))->assertSet('settingsTab', 'computer')
            ->assertSee('Windows-Firewall einschalten')->assertSet('settings.firewall_enabled', '1')->assertSee('IT-Admins');
        $this->assertCount(2, $page->get('gpp')['local_groups']);

        $this->renderPage('ad', 'gpo', ['target' => AdDemo::ouId('Benutzer')])
            ->assertSee('Netzlaufwerke')->assertSee('Desktop und Verknüpfungen');
    }

    public function test_a_share_from_pk95_file_becomes_a_drive_map(): void
    {
        $page = $this->renderPage('ad', 'gpo', ['laufwerk' => '\\\\srv-file01.ad.muster.example\\Technik'])
            ->call('openSettings', AdDemo::gpoId('Netzlaufwerke'))->assertHasNoErrors();
        $this->assertCount(5, $page->get('gpp')['drives']);

        $page->set('gpp.drives.4.letter', 'X')->call('saveSettings')->assertHasNoErrors()->assertSet('settingsFor', null);
        $this->assertCount(5, $page->get('gpp')['drives']);
    }

    public function test_the_dns_page_lists_the_zones(): void
    {
        // names and values are breakable (<wbr>): compare the text
        $this->renderPage('ad', 'dns')
            ->assertSeeText('srv-dc01.ad.muster.example')->assertSeeText('srv-file01.ad.muster.example')->assertSeeText('192.168.10.12')
            ->assertSeeText('pc-empfang.ad.muster.example')->assertSeeText('_ldap._tcp.ad.muster.example');

        $this->renderPage('ad', 'dns', ['zone' => '_msdcs.ad.muster.example'])->assertSeeText('gc._msdcs.ad.muster.example');
        $this->renderPage('ad', 'dns', ['type' => 'CNAME'])->assertSeeText('intranet.ad.muster.example')->assertDontSeeText('pc-empfang.ad.muster.example');
    }

    public function test_the_scripts_page_and_a_script(): void
    {
        $this->renderPage('ad', 'scripts')
            ->assertSee('logon.bat')->assertSee('signatur.ps1')->assertSee('inventar.ps1')->assertSee('\\\\ad.muster.example\\NETLOGON')
            ->call('edit', 'logon.bat')->assertHasNoErrors()->assertSet('form.name', 'logon.bat')
            ->assertSet('form.content', fn (string $content) => str_contains($content, 'net time \\\\srv-dc01'));
    }

    public function test_the_dashboard_figures(): void
    {
        $figures = app(AppFigures::class)->for($this->demoApp('ad'));

        $this->assertTrue($figures['ok']);
        $this->assertTrue($figures['ready']);
        $this->assertSame('ad.muster.example', $figures['realm']);
        $this->assertSame([33, 30, 13, 12, 1], [$figures['users'], $figures['groups'], $figures['computers'], $figures['gpos'], $figures['locked']]);
        $this->assertSame('ok', $figures['time']['status']);
        $this->assertSame([], $figures['warnings']);
    }

    public function test_what_pk95_file_reads_for_the_domain_join(): void
    {
        $join = new DomainJoin($this->demoApp('file'), $this->demoApp('ad'));

        $this->assertSame(['realm' => 'ad.muster.example', 'netbios_domain' => 'MUSTER', 'dc' => ['hostname' => 'srv-dc01', 'ip' => '192.168.10.10']], $join->domain());
        $this->assertFalse($join->ensureDns('ad.muster.example', 'srv-file01.ad.muster.example', '192.168.10.12'), 'the record is there');
    }
}
