<?php

namespace App\Models;

use Database\Factories\UserFactory;
use Illuminate\Database\Eloquent\Attributes\Fillable;
use Illuminate\Database\Eloquent\Attributes\Hidden;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Foundation\Auth\User as Authenticatable;

#[Fillable(['username', 'password'])]
#[Hidden(['password', 'remember_token'])]
class User extends Authenticatable
{
    /** @use HasFactory<UserFactory> */
    use HasFactory;

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'password' => 'hashed',
            'preferences' => 'array',
        ];
    }

    /** A per-user setting (users.preferences), $default when it is not set. */
    public function preference(string $key, mixed $default = null): mixed
    {
        return ($this->preferences ?? [])[$key] ?? $default;
    }

    /** Store a per-user setting; null removes it. */
    public function setPreference(string $key, mixed $value): void
    {
        $prefs = $this->preferences ?? [];
        if ($value === null) {
            unset($prefs[$key]);
        } else {
            $prefs[$key] = $value;
        }
        $this->preferences = $prefs ?: null;
        $this->save();
    }
}
