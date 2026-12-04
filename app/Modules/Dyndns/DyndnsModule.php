<?php

namespace App\Modules\Dyndns;

use App\Modules\Module;

/**
 * PK95 DynDNS (repo pk95dyndns): keeps dynamic DNS records up to date at spDYN, Cloudflare, IPv64,
 * deSEC, DuckDNS, Hetzner, IONOS and others, for IPv4, IPv6 or both (IPv6 also as prefix +
 * interface ID for a host behind the router). Managed through its API (docs/api.md of pk95dyndns):
 * accounts hold the provider credentials (write-only secrets), entries are the DNS names.
 */
class DyndnsModule extends Module
{
    public function pages(): array
    {
        return [
            'overview' => Overview::class,
            'entries' => Entries::class,
            'accounts' => Accounts::class,
            'history' => History::class,
            'settings' => Settings::class,
        ];
    }

    public function minVersion(): ?string
    {
        return '1.0.0';
    }

    public function maxVersion(): ?string
    {
        return '2.0.0';
    }
}
