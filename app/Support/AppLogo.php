<?php

namespace App\Support;

use App\Models\InstalledApp;
use App\Services\Catalog\AppDefinition;

/**
 * The logo of a PK95 app: public/img/apps/<app_id>.svg, one family with Core's logo (Core
 * itself: public/img/logo.svg). Rendered inline by x-app-logo, so it costs no request and
 * stays sharp; below 28px the strokes of the sign get thicker (3.6 instead of 3) to stay
 * legible. Apps without a file keep their icon from the catalog or manifest.
 */
class AppLogo
{
    /** Below this size (px) the sign is drawn with SMALL_STROKE. */
    public const SMALL_BELOW = 28;

    public const SMALL_STROKE = '3.6';

    /** @var array<string, string|null> file contents per app id, per request */
    private static array $files = [];

    /** The app id of an installed app, a catalog definition or a plain id. */
    public static function id(InstalledApp|AppDefinition|string|null $app): string
    {
        return match (true) {
            $app instanceof InstalledApp => $app->app_id,
            $app instanceof AppDefinition => $app->id,
            default => (string) $app,
        };
    }

    public static function path(string $id): ?string
    {
        if ($id === 'core') {
            return public_path('img/logo.svg');
        }
        if (preg_match('/^[a-z0-9][a-z0-9-]*$/', $id) !== 1) {
            return null;
        }

        return public_path("img/apps/{$id}.svg");
    }

    /** The SVG markup of the logo, or null when the app has none. */
    public static function svg(string $id, int $size): ?string
    {
        if (! array_key_exists($id, self::$files)) {
            $path = self::path($id);
            self::$files[$id] = $path !== null && is_file($path) ? trim((string) file_get_contents($path)) : null;
        }
        $svg = self::$files[$id];
        if ($svg === null || ! str_starts_with($svg, '<svg')) {
            return null;
        }
        if ($size < self::SMALL_BELOW && $id !== 'core') {
            $svg = str_replace('stroke-width="3"', 'stroke-width="'.self::SMALL_STROKE.'"', $svg);
        }

        return $svg;
    }

    /** The icon (x-icon name) shown when the app has no logo file. */
    public static function fallbackIcon(InstalledApp|AppDefinition|string|null $app): string
    {
        return match (true) {
            $app instanceof InstalledApp => $app->manifest['icon'] ?? $app->definition()?->icon ?? 'box',
            $app instanceof AppDefinition => $app->icon,
            default => 'box',
        };
    }

    /** Tests: forget the files read so far. */
    public static function flush(): void
    {
        self::$files = [];
    }
}
