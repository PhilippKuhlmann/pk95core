<?php

namespace Tests\Feature;

use App\Models\User;

/**
 * Top bar and sidebar follow PK95 Backup: Heroicons outline icons with stroke-width 1.5 (the
 * menu icon is Backup's exact path), no filled Flowbite icons, and a user chip with the first
 * two letters in a circle and the name next to it.
 */
class LayoutChromeTest extends FeatureTestCase
{
    private const MENU_PATH = 'M3.75 6.75h16.5M3.75 12h16.5m-16.5 5.25h16.5';

    private function topBar(string $html): string
    {
        $this->assertSame(1, preg_match('#<nav\b.*?</nav>#s', $html, $m), 'page has a top bar');

        return $m[0];
    }

    public function test_top_bar_uses_backups_outline_icons(): void
    {
        $this->signIn();
        $nav = $this->topBar($this->get('/')->assertOk()->getContent());

        // drawer button (mobile) and collapse button (desktop) carry Backup's menu path
        $this->assertSame(2, substr_count($nav, 'd="'.self::MENU_PATH.'"'));
        // theme switch: outline moon and sun with the IDs app.js drives
        $this->assertMatchesRegularExpression('/<svg\b[^>]*id="theme-toggle-dark-icon"[^>]*stroke-width="1\.5"/s', $nav);
        $this->assertMatchesRegularExpression('/<svg\b[^>]*id="theme-toggle-light-icon"[^>]*stroke-width="1\.5"/s', $nav);

        // every icon is an outline icon on the 24px grid with stroke-width 1.5
        preg_match_all('/<svg\b[^>]*>/', $nav, $svgs);
        $this->assertNotEmpty($svgs[0]);
        foreach ($svgs[0] as $svg) {
            $this->assertStringContainsString('fill="none"', $svg);
            $this->assertStringContainsString('viewBox="0 0 24 24"', $svg);
            $this->assertStringContainsString('stroke-width="1.5"', $svg);
        }
    }

    public function test_top_bar_has_menu_and_brand_left_theme_and_user_right(): void
    {
        $this->signIn();
        $html = $this->get(route('apps.index'))->assertOk()->getContent();
        $nav = $this->topBar($html);

        // two groups like Backup: menu buttons and the brand (to the dashboard), theme and user
        $this->assertSame(1, preg_match('#^<nav\b[^>]*>\s*<div\b[^>]*>(.*?)</div>\s*<div\b[^>]*>(.*)</div>\s*</nav>$#s', $nav, $groups));
        $this->assertStringContainsString('<a href="'.route('dashboard').'"', $groups[1]);
        $this->assertStringContainsString('aria-label="PK95 Core – Dashboard"', $groups[1]);
        $this->assertStringContainsString('id="theme-toggle"', $groups[2]);
        $this->assertStringContainsString('data-user-chip', $groups[2]);

        // no Dashboard or Apps buttons in the middle any more (the user menu keeps its "Apps" entry)
        $this->assertStringNotContainsString('href="'.route('apps.index').'"', $groups[1]);
        $this->assertDoesNotMatchRegularExpression('#<a\b[^>]*class="bar-btn"#', $nav, 'no icon links in the bar');
        $this->assertSame(1, substr_count($nav, 'href="'.route('dashboard').'"'), 'only the brand');
        $this->assertStringNotContainsString('data-tip="Dashboard"', $nav);
        $this->assertStringNotContainsString('data-tip="Apps"', $nav);

        // both stay in the sidebar, which is also the drawer on phones
        $this->assertSame(1, preg_match('#<aside\b[^>]*id="logo-sidebar".*?</aside>#s', $html, $aside));
        $this->assertMatchesRegularExpression('#href="'.preg_quote(route('dashboard'), '#').'"[^>]*>.*?Dashboard#s', $aside[0]);
        $this->assertMatchesRegularExpression('#href="'.preg_quote(route('apps.index'), '#').'"[^>]*>.*?Apps#s', $aside[0]);
    }

    public function test_sidebar_icons_are_outline_with_stroke_width_one_and_a_half(): void
    {
        $this->signIn();
        $html = $this->get('/')->assertOk()->getContent();
        $this->assertSame(1, preg_match('#<aside\b.*?</aside>#s', $html, $m));

        preg_match_all('/<svg\b[^>]*>/', $m[0], $svgs);
        // app logos (x-app-logo) are pictures, not icons: they draw their own sign
        $icons = array_filter($svgs[0], fn ($svg) => ! str_contains($svg, 'data-app-logo'));
        $this->assertNotEmpty($icons);
        foreach ($icons as $svg) {
            $this->assertStringContainsString('fill="none"', $svg);
            $this->assertStringContainsString('stroke-width="1.5"', $svg);
        }
    }

    public function test_user_chip_shows_initials_and_name(): void
    {
        $this->actingAs(User::factory()->create(['username' => 'muster']));
        $nav = $this->topBar($this->get('/')->assertOk()->getContent());

        $this->assertSame(1, preg_match('#<button\b[^>]*data-user-chip[^>]*>(.*?)</button>#s', $nav, $chip));
        $this->assertMatchesRegularExpression('#rounded-full[^"]*bg-cerulean-100[^"]*"[^>]*>\s*mu\s*</span>#', $chip[1], 'circle with the first two letters');
        $this->assertMatchesRegularExpression('#max-\[720px\]:hidden"[^>]*>\s*muster\s*</span>#', $chip[1], 'name next to it, hidden on narrow screens');
        $this->assertStringNotContainsString('<svg', $chip[1], 'no generic person icon');
    }
}
