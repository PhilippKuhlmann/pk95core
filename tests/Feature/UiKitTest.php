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

    public function test_login_offers_remember_and_passkey_below_the_button(): void
    {
        $html = UiKitCommand::render('ui-kit.login');

        $this->assertStringContainsString('name="remember"', $html);
        // the passkey is offered only below the form, never as a suggestion in the user name field
        $this->assertStringNotContainsString('webauthn', $html);
        $this->assertStringContainsString('autocomplete="username"', $html);
        $this->assertStringContainsString('x-data="pk95PasskeyLogin"', $html);
        // the passkey sits below the password form, behind "oder"
        $this->assertGreaterThan(strpos($html, '</form>'), strpos($html, 'data-passkey-login'));
        $this->assertStringContainsString('Mit Passkey anmelden', $html);
    }

    public function test_demo_blocks_for_login_and_pages(): void
    {
        $login = UiKitCommand::render('ui-kit.login');
        $this->assertMatchesRegularExpression('/<!-- PK95:DEMO .*?data-demo-login.*?pk95-demo-2026.*?<!-- \/PK95:DEMO -->/s', $login);

        $layout = UiKitCommand::render('ui-kit.layout');
        $this->assertMatchesRegularExpression('/<!-- PK95:DEMO .*?data-demo-banner.*?<!-- \/PK95:DEMO -->/s', $layout);
    }

    public function test_account_page_lists_passkeys_and_the_menu_links_to_it(): void
    {
        $account = UiKitCommand::render('ui-kit.account');
        $this->assertStringContainsString('x-data="pk95Passkeys"', $account);
        $this->assertStringContainsString('Passkey hinzufügen', $account);

        $this->assertStringContainsString('href="/account"', UiKitCommand::render('ui-kit.layout'));
    }

    public function test_kit_script_registers_the_passkey_components(): void
    {
        $js = (string) file_get_contents(base_path('ui-kit/dist/pk95.js'));
        foreach (['pk95PasskeyLogin', 'pk95Passkeys', '/login/passkey/options', '/account/passkeys'] as $needle) {
            $this->assertStringContainsString($needle, $js);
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
