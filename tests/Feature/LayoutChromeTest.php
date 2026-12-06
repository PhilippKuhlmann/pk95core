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
