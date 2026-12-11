<?php

namespace Tests\Feature;

use App\Console\Commands\UiKitCommand;
use Illuminate\Support\Facades\File;

class UiKitTest extends FeatureTestCase
{
    public function test_committed_templates_match_core_components(): void
    {
        foreach (UiKitCommand::TEMPLATES as $file => $view) {
            $this->assertSame(
                file_get_contents(base_path('ui-kit/templates/'.$file)),
                UiKitCommand::render($view),
                "ui-kit/templates/{$file} is stale: run npm run ui-kit",
            );
        }
    }

    public function test_templates_are_static_html_with_placeholders(): void
    {
        foreach (UiKitCommand::TEMPLATES as $view) {
            $html = UiKitCommand::render($view);
            $this->assertStringNotContainsString('wire:', $html);
            $this->assertStringContainsString('/ui/pk95.css', $html);
            $this->assertStringContainsString('__APP_NAME__', $html);
        }
    }

    public function test_command_writes_icons_logos_fonts_and_templates(): void
    {
        $out = sys_get_temp_dir().'/pk95-ui-kit-'.bin2hex(random_bytes(4));
        $this->artisan('pk95:ui-kit', ['--out' => $out])->assertSuccessful();

        $icons = json_decode((string) file_get_contents($out.'/dist/icons.json'), true);
        foreach (['cog', 'trash', 'menu', 'sun', 'moon'] as $name) {
            $this->assertArrayHasKey($name, $icons);
        }
        $this->assertStringContainsString('<symbol id="cog"', (string) file_get_contents($out.'/dist/icons.svg'));
        $this->assertFileExists($out.'/dist/logos/core.svg');
        $this->assertFileExists($out.'/dist/logos/time.svg');
        $this->assertFileExists($out.'/dist/theme.js');
        $this->assertNotEmpty(glob($out.'/dist/fonts/*.woff2'));
        $this->assertFileExists($out.'/templates/components.html');

        File::deleteDirectory($out);
    }

    public function test_the_built_kit_is_committed(): void
    {
        foreach (['pk95.css', 'pk95.js', 'theme.js', 'icons.svg'] as $file) {
            $this->assertFileExists(base_path('ui-kit/dist/'.$file));
        }
        $this->assertStringContainsString('/* PK95 UI kit: fonts */', (string) file_get_contents(base_path('ui-kit/dist/pk95.css')));
    }
}
