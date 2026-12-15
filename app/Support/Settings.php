<?php

namespace App\Support;

use App\Demo\DemoLock;
use App\Demo\DemoLocked;
use Illuminate\Support\Facades\DB;

/**
 * Key/value application settings stored as JSON in the "settings" table.
 */
class Settings
{
    /**
     * @return array<string, mixed>
     */
    public static function defaults(): array
    {
        return (array) config('pk95.defaults', []);
    }

    public static function get(string $key): mixed
    {
        $raw = DB::table('settings')->where('key', $key)->value('value');
        if ($raw === null) {
            return static::defaults()[$key] ?? null;
        }

        return json_decode($raw, true);
    }

    /**
     * @return array<string, mixed>
     */
    public static function all(): array
    {
        $out = static::defaults();
        foreach (DB::table('settings')->get(['key', 'value']) as $row) {
            $out[$row->key] = json_decode($row->value, true);
        }

        return $out;
    }

    /** Whether the key was saved at all (an explicitly saved empty value counts, the default does not). */
    public static function stored(string $key): bool
    {
        return DB::table('settings')->where('key', $key)->exists();
    }

    public static function put(string $key, mixed $value): void
    {
        if (DemoLock::active()) {
            throw new DemoLocked;
        }
        DB::table('settings')->upsert(
            [['key' => $key, 'value' => json_encode($value, JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES)]],
            ['key'],
            ['value'],
        );
    }
}
