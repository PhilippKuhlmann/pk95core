<?php

namespace Tests\Feature\Demo;

use App\Modules\File\FileModule;
use App\Services\Dashboard\AppFigures;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Cache;

/**
 * PK95 File in demo mode: srv-file01 in ad.muster.example with its shares, snapshots, sessions
 * and open files, answered by App\Demo\Apps\FileDemo.
 */
class FileDemoTest extends DemoTestCase
{
    public function test_the_manifest_announces_every_page(): void
    {
        $menu = array_column($this->demoApp('file')->manifest['menu'], 'key');

        $this->assertSame(array_keys((new FileModule)->pages()), $menu);
    }

    public function test_the_server_page_shows_the_joined_file_server(): void
    {
        $this->renderPage('file', 'server')
            ->assertSee('srv-file01.ad.muster.example')->assertSee('192.168.10.12')->assertSee('Vertrauensstellung in Ordnung')
            ->assertSee('Speicherplatz')->assertSee('frei von 2,0 TB')->assertSee('Vorgängerversionen')
            ->assertSee('Freigabe „Buchhaltung“: 93 % des Kontingents belegt.')
            ->assertSee('macOS-Unterstützung')
            ->assertDontSee('Einrichtungsassistent')->assertDontSee('Der Beitritt ist nicht gestartet');
    }

    public function test_saving_the_settings_keeps_the_form(): void
    {
        $this->renderPage('file', 'server')
            ->call('saveSettings')->assertHasNoErrors()
            ->assertSet('settings.min_protocol', 'SMB3_00')->assertSet('settings.macos', true)->assertSet('settingsNotice', null);
    }

    public function test_the_shares_page_lists_the_shares_with_rights_and_usage(): void
    {
        $page = $this->renderPage('file', 'shares');
        foreach (['Allgemein', 'Buchhaltung', 'Vertrieb', 'Technik', 'Scans', 'Home'] as $share) {
            $page->assertSee('data-share="'.$share.'"', false);
        }
        $page->assertSee('\\\\srv-file01.ad.muster.example\\Buchhaltung')->assertSee('Buchhaltung: Ändern, Geschäftsführung: Lesen')
            ->assertSee('Kontingent fast voll')->assertSee('93,1 GB');
    }

    public function test_a_share_opens_with_its_settings_and_snapshots(): void
    {
        $this->renderPage('file', 'shares')
            ->call('edit', 'Technik')->assertHasNoErrors()->assertSet('editing', 'Technik')
            ->assertSet('form.description', 'CAD-Zeichnungen, Projektordner und Prüfprotokolle')->assertSet('form.soft_quota.size_gb', '500')
            ->assertSee('MUSTER\\Domain Admins')->assertDontSee('Unbekannt (S-1-5-21')
            ->call('cancel')
            ->call('openSnapshots', 'Technik')->assertSee('Vorgängerversionen von Technik')->assertSee('von Hand')->assertSee('wöchentlich')
            ->assertDontSee('Noch keine Vorgängerversionen.');
    }

    public function test_the_sessions_page_shows_who_works_on_what(): void
    {
        $this->renderPage('file', 'sessions')
            ->assertSee('MUSTER\\l.fischer')->assertSee('PC-BUCHHALTUNG1')->assertSee('MAC-BECKER')
            ->assertSee('Grundriss_EG_rev3.dwg')->assertSee('Bilanz_2025_Entwurf.xlsx');

        $this->renderPage('file', 'sessions', ['freigabe' => 'Vertrieb'])
            ->assertSee('ANG-2026-0412_Stadtwerke_Musterstadt.docx')->assertDontSee('Bilanz_2025_Entwurf.xlsx');
    }

    public function test_the_dashboard_figures_answer_on_a_weekend_and_early_on_a_monday(): void
    {
        // snapshots run on weekdays only: the last one lies up to three days back
        foreach (['2026-12-06 10:00', '2026-12-07 05:00'] as $now) {
            $this->travelTo(Carbon::parse($now, 'Europe/Berlin'));
            Cache::flush();
            $figures = app(AppFigures::class)->for($this->demoApp('file'));
            $this->assertTrue($figures['ok'], $now);
            $this->assertTrue($figures['ready'], $now);
        }
    }

    public function test_the_dashboard_figures_answer(): void
    {
        $figures = app(AppFigures::class)->for($this->demoApp('file'));

        $this->assertTrue($figures['ok']);
        $this->assertTrue($figures['ready']);
        $this->assertSame('srv-file01.ad.muster.example', $figures['fqdn']);
        $this->assertSame(6, $figures['shares']);
        $this->assertSame(9, $figures['sessions']);
        $this->assertSame('ok', $figures['diskTone']);
        $this->assertGreaterThan(50, $figures['snapshots']);
        $this->assertSame([['text' => 'PK95 File: Freigabe „Buchhaltung“: 93 % des Kontingents belegt.', 'page' => 'shares', 'tone' => 'warn']], $figures['warnings']);
    }
}
