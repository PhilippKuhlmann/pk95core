<?php

namespace Tests\Feature;

use App\Livewire\Apps\Show;
use App\Models\InstalledApp;
use App\Modules\Ad\Groups;
use App\Services\Apps\AppManager;
use App\Support\AppLogo;
use Livewire\Livewire;

/**
 * x-app-logo: the app's SVG from public/img/apps inline (Core's own logo for "core"), thicker
 * strokes below 28px, the old icon tile when there is no file. Page titles of app pages and
 * their loading skeletons carry the logo.
 */
class AppLogoTest extends FeatureTestCase
{
    private const APPS = ['ad', 'dns', 'proxy', 'uptime', 'file', 'proxapps', 'dyndns', 'time'];

    protected function setUp(): void
    {
        parent::setUp();
        AppLogo::flush();
    }

    public function test_every_catalog_app_has_a_logo_of_the_family(): void
    {
        foreach (self::APPS as $id) {
            $svg = (string) file_get_contents(public_path("img/apps/{$id}.svg"));
            $this->assertStringStartsWith('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">', $svg, $id);
            // the frame of the Core logo: dark square, three blue fields, the sign in the fourth
            $this->assertStringContainsString('<rect x="6" y="6" width="52" height="52" rx="5" fill="#0d1e35"/>', $svg, $id);
            $this->assertSame(1, substr_count($svg, 'fill="#3391f0"'), $id);
            $this->assertSame(2, substr_count($svg, 'fill="#59b0ff"'), $id);
            $this->assertStringContainsString('stroke="#bce0ff" stroke-width="3"', $svg, $id);
        }
    }

    public function test_logo_renders_inline_with_size_and_thicker_strokes_when_small(): void
    {
        $big = (string) $this->blade('<x-app-logo app="proxy" :size="44" class="ring-1" />');
        $this->assertMatchesRegularExpression('/^\s*<svg class="shrink-0 ring-1" width="44" height="44" aria-hidden="true" focusable="false" data-app-logo="proxy"/', $big);
        $this->assertStringContainsString('stroke-width="3"', $big);

        $small = (string) $this->blade('<x-app-logo app="proxy" :size="20" />');
        $this->assertStringContainsString('width="20"', $small);
        $this->assertStringContainsString('stroke-width="'.AppLogo::SMALL_STROKE.'"', $small);
        $this->assertStringNotContainsString('stroke-width="3"', $small);

        // an installed app and a catalog definition give the same logo
        $app = InstalledApp::factory()->make(['app_id' => 'dns']);
        $this->assertStringContainsString('data-app-logo="dns"', (string) $this->blade('<x-app-logo :app="$a" />', ['a' => $app]));
    }

    public function test_core_gets_its_own_logo(): void
    {
        $html = (string) $this->blade('<x-app-logo app="core" :size="16" />');
        $this->assertStringContainsString('data-app-logo="core"', $html);
        $this->assertStringContainsString('width="16"', $html);
        $this->assertStringNotContainsString(AppLogo::SMALL_STROKE, $html, "Core's logo stays as it is");
    }

    public function test_without_a_file_the_icon_tile_stands_in(): void
    {
        $html = (string) $this->blade('<x-app-logo app="nope" :size="20" icon="list" />');
        $this->assertStringNotContainsString('data-app-logo=', $html);
        $this->assertStringContainsString('data-app-logo-fallback="nope"', $html);
        $this->assertStringContainsString('width: 20px; height: 20px', $html);
        $this->assertStringContainsString('<svg', $html, 'the icon');

        // no way out of public/img/apps
        $this->assertNull(AppLogo::path('../logo'));
        $this->assertStringContainsString('data-app-logo-fallback', (string) $this->blade('<x-app-logo app="../logo" />'));

        // the icon of an installed app without a logo: from its manifest
        $app = InstalledApp::factory()->make(['app_id' => 'demo', 'manifest' => ['icon' => 'globe']]);
        $this->assertSame('globe', AppLogo::fallbackIcon($app));
    }

    public function test_app_pages_show_the_logo_in_the_title_and_the_skeleton(): void
    {
        $this->signIn();
        $demo = app(AppManager::class)->activate('demo')->refresh();

        // a Livewire page with an InstalledApp: the logo (here the fallback) before the title
        $html = Livewire::test(Show::class, ['installedApp' => $demo])->html();
        $this->assertMatchesRegularExpression('#<h1\b[^>]*>(?:\s|<!--.*?-->)*<span[^>]*data-app-logo-fallback="demo"#', $html);

        // the loading skeleton of a module page gets the app along
        $ad = InstalledApp::factory()->create(['app_id' => 'ad', 'status' => InstalledApp::RUNNING]);
        $skeleton = (new Groups)->placeholder(['installedApp' => $ad])->render();
        $this->assertMatchesRegularExpression('#<h1\b[^>]*>(?:\s|<!--.*?-->)*<svg[^>]*data-app-logo="ad"#', $skeleton);
        $this->assertStringNotContainsString('data-app-logo', (new Groups)->placeholder()->render());

        // the sidebar group of the running app
        $this->get('/')->assertOk()->assertSee('data-app-logo-fallback="demo"', false);
    }
}
