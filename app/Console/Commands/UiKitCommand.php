<?php

namespace App\Console\Commands;

use Illuminate\Console\Command;
use Illuminate\Support\Facades\File;
use Illuminate\Support\ViewErrorBag;

/**
 * The PK95 UI kit (ui-kit/README.md): the design of Core for the standalone interfaces of the
 * apps. "npm run ui-kit" builds ui-kit/dist/pk95.css and pk95.js with Vite and then runs this
 * command, which adds what Vite does not make:
 *
 *  - dist/fonts, the Space Grotesk files, and their @font-face rules at the end of pk95.css
 *    (Vite would inline them as base64 in a library build)
 *  - dist/theme.js, the light/dark switch for <head>
 *  - dist/icons.svg (a sprite) and dist/icons.json, the icons of x-icon
 *  - dist/logos, Core's logo and the logos of the apps
 *  - templates/*.html, the page shell, the login page and the component gallery, rendered
 *    from Core's own Blade components, so the markup of the apps is the markup of Core
 *
 * --out writes somewhere else (the test compares a fresh render with the committed templates).
 */
class UiKitCommand extends Command
{
    protected $signature = 'pk95:ui-kit {--out= : Zielordner statt ui-kit/}';

    protected $description = 'UI-Kit für die eigenständigen App-Oberflächen erzeugen (Vorlagen, Icons, Logos, Schriften)';

    /** Template file => view that renders it. */
    public const TEMPLATES = [
        'layout.html' => 'ui-kit.layout',
        'login.html' => 'ui-kit.login',
        'components.html' => 'ui-kit.components',
        'account.html' => 'ui-kit.account',
    ];

    private const FONT_MARKER = '/* PK95 UI kit: fonts */';

    public function handle(): int
    {
        $root = rtrim((string) ($this->option('out') ?: base_path('ui-kit')), '/');
        $dist = $root.'/dist';
        File::ensureDirectoryExists($dist.'/fonts');
        File::ensureDirectoryExists($dist.'/logos');
        File::ensureDirectoryExists($root.'/templates');

        foreach (File::glob(public_path('fonts/*.woff2')) as $font) {
            File::copy($font, $dist.'/fonts/'.basename($font));
        }
        $css = $dist.'/pk95.css';
        if (is_file($css) && ! str_contains((string) file_get_contents($css), self::FONT_MARKER)) {
            file_put_contents($css, "\n".self::FONT_MARKER."\n".file_get_contents(base_path('ui-kit/src/fonts.css')), FILE_APPEND);
        }

        File::copy(base_path('ui-kit/src/theme.js'), $dist.'/theme.js');

        $icons = self::icons();
        file_put_contents($dist.'/icons.json', json_encode($icons, JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES)."\n");
        file_put_contents($dist.'/icons.svg', self::sprite($icons));

        File::copy(public_path('img/logo.svg'), $dist.'/logos/core.svg');
        foreach (File::glob(public_path('img/apps/*.svg')) as $logo) {
            File::copy($logo, $dist.'/logos/'.basename($logo));
        }

        foreach (self::TEMPLATES as $file => $view) {
            file_put_contents($root.'/templates/'.$file, self::render($view));
        }

        $this->components->info("UI-Kit geschrieben: {$root}");

        return self::SUCCESS;
    }

    /** A template as static HTML: no Livewire attributes, no runs of empty lines. */
    public static function render(string $view): string
    {
        config(['session.driver' => 'array']);
        view()->share('errors', new ViewErrorBag);

        $html = view($view)->render();
        $html = preg_replace('/\s+wire:[\w.:-]+(="[^"]*")?/', '', $html);
        $html = preg_replace('/[ \t]+$/m', '', $html);
        $html = preg_replace("/\n{3,}/", "\n\n", $html);

        return trim($html)."\n";
    }

    /**
     * The icons of x-icon (resources/views/components/icon.blade.php): name => path data.
     *
     * @return array<string, string>
     */
    public static function icons(): array
    {
        $source = (string) file_get_contents(resource_path('views/components/icon.blade.php'));
        preg_match_all("/^\s*'([a-z0-9-]+)' => '([^']+)',$/m", $source, $m, PREG_SET_ORDER);

        $icons = [];
        foreach ($m as [, $name, $path]) {
            $icons[$name] = $path;
        }
        ksort($icons);

        return $icons;
    }

    /**
     * An SVG sprite of the icons. Use: <svg class="h-5 w-5" fill="none" stroke="currentColor"
     * stroke-width="1.5" aria-hidden="true"><use href="/ui/icons.svg#cog"/></svg>
     *
     * @param  array<string, string>  $icons
     */
    public static function sprite(array $icons): string
    {
        $out = "<svg xmlns=\"http://www.w3.org/2000/svg\">\n";
        foreach ($icons as $name => $path) {
            $out .= "  <symbol id=\"{$name}\" viewBox=\"0 0 24 24\"><path stroke-linecap=\"round\" stroke-linejoin=\"round\" d=\"{$path}\"/></symbol>\n";
        }

        return $out."</svg>\n";
    }
}
