<?php

namespace App\Models;

use Database\Factories\UserFactory;
use Illuminate\Database\Eloquent\Attributes\Fillable;
use Illuminate\Database\Eloquent\Attributes\Hidden;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Foundation\Auth\User as Authenticatable;
use Laravel\Passkeys\Contracts\PasskeyUser;
use Laravel\Passkeys\PasskeyAuthenticatable;

#[Fillable(['username', 'password'])]
#[Hidden(['password', 'remember_token'])]
class User extends Authenticatable implements PasskeyUser
{
    /** @use HasFactory<UserFactory> */
    use HasFactory;

    use PasskeyAuthenticatable;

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

    /** Shown by the device next to the passkey. */
    public function getPasskeyDisplayName(): string
    {
        return $this->username;
    }

    public function getPasskeyUsername(): string
    {
        return $this->username;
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
