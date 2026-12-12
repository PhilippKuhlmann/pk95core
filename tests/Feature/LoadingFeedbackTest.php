<?php

namespace Tests\Feature;

use App\Models\InstalledApp;
use App\Modules\Module;
use Illuminate\Support\Facades\Blade;
use Illuminate\Support\Facades\Http;
use Illuminate\View\ViewException;

/**
 * Feedback while a user action reloads data: switchers (x-segments, x-tabs), filters
 * (x-input.search, x-input.combobox), "Ältere laden" (x-input.button loading=…) and the data
 * areas (x-loading-area) carry wire:loading with a wire:target of exactly those actions and
 * properties, never of a poll, so a poll dims nothing.
 */
class LoadingFeedbackTest extends FeatureTestCase
{
    private function render(string $blade, array $data = []): string
    {
        return Blade::render($blade, $data);
    }

    public function test_segments_call_the_action_and_target_it(): void
    {
        $html = $this->render('<x-segments :options="$o" active="24h" action="setRange" label="Zeitraum" />',
            ['o' => ['1h' => '1 Std.', '24h' => '24 Std.', '7d' => '7 Tage']]);

        $this->assertStringContainsString('role="group" aria-label="Zeitraum" data-segments="joined"', $html);
        $this->assertStringContainsString('wire:loading.delay.short.attr="aria-busy" wire:target="setRange"', $html);
        $this->assertStringContainsString('wire:click="setRange(&#039;7d&#039;)" aria-pressed="false"', $html);
        $this->assertStringContainsString('wire:click="setRange(&#039;24h&#039;)" aria-pressed="true"', $html);
    }

    public function test_segments_with_a_model_set_the_property_and_target_it(): void
    {
        $html = $this->render('<x-segments variant="chips" :options="[24 => \'24 Std.\', 168 => \'7 Tage\']" :active="168" model="hours" label="Zeitraum" />');
        $this->assertStringContainsString('data-segments="chips"', $html);
        $this->assertStringContainsString('wire:target="hours"', $html);
        $this->assertStringContainsString('wire:click="$set(&#039;hours&#039;, 168)" aria-pressed="true"', $html);

        // a bool property: the keys 0 and 1 are false and true
        $html = $this->render('<x-segments :options="[0 => \'Nur Seiten\', 1 => \'Alle\']" :active="true" model="all" label="Was" />');
        $this->assertStringContainsString('wire:click="$set(&#039;all&#039;, false)" aria-pressed="false"', $html);
        $this->assertStringContainsString('wire:click="$set(&#039;all&#039;, true)" aria-pressed="true"', $html);
    }

    public function test_segments_need_an_action_or_a_model(): void
    {
        $this->expectException(ViewException::class);
        $this->render('<x-segments :options="[1 => \'a\']" label="x" />');
    }

    public function test_a_loading_area_targets_the_given_actions_and_needs_them(): void
    {
        $html = $this->render('<x-loading-area target="setRange, host" class="mt-2"><p>Daten</p></x-loading-area>');
        $this->assertMatchesRegularExpression('/<div class="loading-area mt-2" wire:loading\.delay\.short\.attr="aria-busy" wire:target="setRange, host" data-loading-area>/', $html);
        $this->assertStringContainsString('wire:target="a, b"', $this->render('<x-loading-area :target="[\'a\', \'b\']">x</x-loading-area>'));
        // :spinner="false" only dims: no corner spinner on top of the content
        $this->assertStringContainsString('class="loading-area loading-quiet"', $this->render('<x-loading-area target="a" :spinner="false">x</x-loading-area>'));

        try {
            $this->render('<x-loading-area target=" ">x</x-loading-area>');
            $this->fail('an area without a target would dim on every poll');
        } catch (ViewException $e) {
            $this->assertStringContainsString('x-loading-area needs a target', $e->getMessage());
        }
    }

    public function test_a_loading_area_can_say_that_it_takes_a_while(): void
    {
        $html = $this->render('<x-loading-area target="setRange" slow="Lange Zeiträume brauchen etwas …"><p>Daten</p></x-loading-area>');
        // hidden until the area is busy for about 3 s (.loading-slow in app.css), not dimmed itself
        $this->assertStringContainsString('<p class="loading-slow" role="status" data-loading-slow>Lange Zeiträume brauchen etwas …</p>', $html);
        $this->assertStringNotContainsString('data-loading-slow', $this->render('<x-loading-area target="setRange">x</x-loading-area>'));
    }

    public function test_tabs_search_combobox_and_load_more_target_their_own_action(): void
    {
        $tabs = $this->render('<x-tabs :tabs="[\'a\' => \'A\', \'b\' => \'B\']" active="a" action="show" />');
        $this->assertMatchesRegularExpression('/role="tablist"[^>]*wire:loading\.delay\.short\.attr="aria-busy" wire:target="show"/', $tabs);

        $search = $this->render('<x-input.search wire:model.live.debounce.300ms="q" placeholder="Suche" />');
        $this->assertStringContainsString('wire:loading.remove.delay.short wire:target="q"', $search);
        $this->assertMatchesRegularExpression('/wire:loading\.delay\.short wire:target="q" class="loading-spinner/', $search);

        $combo = $this->render('<x-input.combobox wire:model.live="host" label="Host" :options="[\'a\' => \'a\']" />');
        $this->assertStringContainsString('wire:loading.delay.short.attr="aria-busy" wire:target="host"', $combo);
        $this->assertStringContainsString('group-aria-busy/combobox:block', $combo);

        $more = $this->render('<x-input.button type="button" color="gray" wire:click="older" loading="older">Ältere laden</x-input.button>');
        $this->assertStringContainsString('wire:loading.delay.short.attr="aria-busy" wire:target="older" data-busy-button="dark"', $more);
        $this->assertStringNotContainsString('wire:target', $this->render('<x-input.button>Speichern</x-input.button>'));
    }

    /**
     * Every module page: each wire:target names a real action or property of its page and none
     * is the poll of the page ($refresh or its method), so a poll never dims or spins.
     */
    public function test_no_module_page_shows_loading_feedback_for_its_poll(): void
    {
        $this->signIn();
        $modules = (require base_path('config/pk95.php'))['modules'];
        config(['pk95.catalog_dir' => base_path('catalog'), 'pk95.modules' => $modules]);
        Http::fake(fn () => Http::response([]));
        $areas = 0;

        foreach ($modules as $id => $class) {
            /** @var Module $module */
            $module = new $class;
            $version = $module->minVersion() ?? '1.0.0';
            $app = InstalledApp::factory()->create([
                'app_id' => $id, 'version' => $version,
                'manifest' => ['id' => $id, 'name' => "PK95 {$id}", 'version' => $version, 'protocol' => 1, 'icon' => 'box',
                    'menu' => array_map(fn ($k) => ['key' => $k, 'label' => $k, 'icon' => 'box'], array_keys($module->pages())),
                    'capabilities' => [], 'events' => []],
            ]);

            foreach ($module->pages() + $module->subPages() as $key => $page) {
                $html = $this->get(route('apps.page', [$app, $key]))->getContent();
                $main = str_contains($html, '<main') ? substr($html, strpos($html, '<main')) : $html;
                preg_match_all('/wire:poll[.\w]*(?:="([^"]*)")?/', $main, $polls);
                $pollMethods = array_unique(array_merge(['$refresh'], array_filter($polls[1])));
                preg_match_all('/wire:target="([^"]*)"/', $main, $targets);
                $areas += substr_count($main, 'data-loading-area');

                foreach ($targets[1] as $list) {
                    $this->assertNotSame('', trim($list), "{$id}/{$key}: empty wire:target");
                    foreach (array_map('trim', explode(',', html_entity_decode($list, ENT_QUOTES))) as $target) {
                        $name = explode('(', $target)[0];
                        $root = explode('.', $name)[0];
                        $this->assertNotContains($name, $pollMethods, "{$id}/{$key}: {$name} is the poll");
                        $this->assertTrue(method_exists($page, $name) || property_exists($page, $root),
                            "{$id}/{$key}: wire:target {$name} is no action or property of ".class_basename($page));
                    }
                }
            }
        }
        $this->assertGreaterThan(5, $areas, 'the data areas of the pages render');
    }
}
