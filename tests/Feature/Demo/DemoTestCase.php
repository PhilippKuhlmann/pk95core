<?php

namespace Tests\Feature\Demo;

use App\Demo\DemoBackend;
use App\Models\InstalledApp;
use App\Models\User;
use App\Services\Apps\AppRegistry;
use Database\Seeders\DemoSeeder;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Livewire\Features\SupportTesting\Testable;
use Livewire\Livewire;
use Tests\TestCase;

/**
 * Demo mode switched on as "php artisan pk95:demo" does: the real catalog and modules, the
 * DemoSeeder's apps and DemoBackend answering Docker and every app API.
 */
abstract class DemoTestCase extends TestCase
{
    use RefreshDatabase;

    /** Texts a page shows when an app call failed - none may appear in the demo. */
    protected const FAILURES = [
        'Die App antwortet mit HTTP',
        'Nicht gefunden (Demo)',
        'App nicht erreichbar',
        'Die Antwort der App war nicht lesbar',
    ];

    protected function setUp(): void
    {
        parent::setUp();
        // writable: these tests check the sample data and the fake apps; DemoReadOnlyTest the lock
        config(['pk95.demo' => true, 'pk95.demo_writable' => true, 'pk95.catalog_dir' => base_path('catalog')]);
        $this->withoutVite();
        DemoBackend::install();
        $this->seed(DemoSeeder::class);
        $this->actingAs(User::query()->firstOrFail());
    }

    protected function demoApp(string $appId): InstalledApp
    {
        return InstalledApp::query()->where('app_id', $appId)->firstOrFail();
    }

    /**
     * Render a module page (menu key or sub page) the way ModulePageController resolves it and
     * check that no app call failed.
     *
     * @param  array<string, mixed>  $query  values of the page URL (LoadsLazily::QUERY and #[Url])
     */
    protected function renderPage(string $appId, string $key, array $query = []): Testable
    {
        $app = $this->demoApp($appId);
        $component = app(AppRegistry::class)->page($app, $key);
        $this->assertNotNull($component, "{$appId}/{$key}: no page (menu key missing in the demo manifest?)");

        $pageQuery = method_exists($component, 'pageQueryFrom') ? $component::pageQueryFrom($query) : [];
        $test = Livewire::withQueryParams($query)
            ->test($component, ['installedApp' => $app, 'pageQuery' => $pageQuery])
            ->assertOk();
        foreach (self::FAILURES as $failure) {
            $test->assertDontSee($failure);
        }

        return $test;
    }
}
