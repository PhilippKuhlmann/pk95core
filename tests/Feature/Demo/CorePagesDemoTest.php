<?php

namespace Tests\Feature\Demo;

use App\Demo\DemoBackend;
use App\Livewire\Apps\Index as AppsIndex;
use App\Livewire\Apps\Show as AppShow;
use App\Livewire\Automation\Index as AutomationIndex;
use App\Livewire\Dashboard;
use App\Livewire\Dashboard\AppPanel;
use App\Livewire\Events\Index as EventsIndex;
use App\Livewire\Notifications\Index as NotificationsIndex;
use App\Livewire\Settings\Index as SettingsIndex;
use App\Livewire\Settings\Updates as SettingsUpdates;
use App\Models\InstalledApp;
use App\Models\User;
use Livewire\Livewire;

/**
 * Core's own pages in demo mode: all demo apps running, events, channels, automation.
 */
class CorePagesDemoTest extends DemoTestCase
{
    public function test_every_demo_app_is_installed_and_running(): void
    {
        $this->assertSame(
            collect(array_keys(DemoBackend::APPS))->sort()->values()->all(),
            InstalledApp::query()->where('status', InstalledApp::RUNNING)->orderBy('app_id')->pluck('app_id')->all(),
        );
    }

    public function test_core_pages_render(): void
    {
        Livewire::test(Dashboard::class)->assertOk();
        Livewire::test(AppsIndex::class)->assertOk()->assertSee('PK95 Proxy');
        Livewire::test(EventsIndex::class)->assertOk()->assertSee('drucker-eg ist nicht erreichbar');
        Livewire::test(NotificationsIndex::class)->assertOk()->assertSee('IT-Bereitschaft (Telegram)');
        Livewire::test(AutomationIndex::class)->assertOk()->assertSee('muster.example');
        Livewire::test(SettingsIndex::class)->assertOk();
        Livewire::test(SettingsUpdates::class)->assertOk();
    }

    public function test_every_page_shows_the_demo_banner(): void
    {
        $this->actingAs(User::query()->firstOrFail());
        $this->get('/')->assertOk()->assertSee('data-demo-banner', false)->assertSee('Alle Daten sind Beispieldaten');
    }

    public function test_app_details_and_dashboard_panels_render(): void
    {
        foreach (InstalledApp::query()->get() as $app) {
            Livewire::test(AppShow::class, ['installedApp' => $app])->assertOk()->assertSee($app->displayName());
            $panel = Livewire::test(AppPanel::class, ['appId' => $app->app_id])->assertOk();
            foreach (self::FAILURES as $failure) {
                $panel->assertDontSee($failure);
            }
        }
    }

    public function test_the_sidebar_lists_the_module_pages(): void
    {
        $this->get('/events')->assertOk()->assertSee('/apps/proxy/', false)->assertSee('/apps/dns/', false);
    }
}
