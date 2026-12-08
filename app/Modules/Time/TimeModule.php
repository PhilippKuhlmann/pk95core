<?php

namespace App\Modules\Time;

use App\Modules\Module;

/**
 * PK95 Time (repo pk95time): an NTP server for the LAN, chrony in the container, managed through
 * its API (docs/api.md of pk95time). chronyd runs with -x: it never sets the clock (the Proxmox
 * host does), it measures the host clock against the sources and serves corrected time on the
 * app's own LAN address. The network wizard (own IP address) lives on the overview while the
 * server is unconfigured and later in the settings.
 */
class TimeModule extends Module
{
    public function pages(): array
    {
        return [
            'overview' => Overview::class,
            'sources' => Sources::class,
            'clients' => Clients::class,
            'client-setup' => ClientSetup::class,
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
