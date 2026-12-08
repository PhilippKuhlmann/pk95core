<?php

namespace App\Modules\Time;

use App\Models\InstalledApp;
use App\Modules\Concerns\LoadsLazily;
use App\Modules\Time\Concerns\TimePage;
use Livewire\Component;

/**
 * PK95 Time → Clients einrichten: instructions per system with the server address filled in (GET
 * /api/client-setup: dns_name if set, else the IPv4 address; the texts live here, not in the
 * app). Router and DHCP get the IPv4 address (option 42 carries addresses only). The Proxmox host
 * gets a warning instead: chronyd -x passes the host clock on, so the host must keep its
 * external sources. With PK95 DNS installed, the panel shows the A (and AAAA) records Core keeps
 * there for dns_name (TimeDns: created and moved automatically), with „Jetzt abgleichen“ and,
 * for a record Core did not create, „Von Core pflegen lassen“.
 */
class ClientSetup extends Component
{
    use LoadsLazily;
    use TimePage;

    public const PLACEHOLDER = [['header', 'Clients einrichten', 'sub' => 1], ['panel', 'h-32'], ['panels', 4, 'h-48', 'xl:grid-cols-2']];

    /** „Jetzt abgleichen“: create or move Core's records for PK95 Time in PK95 DNS */
    public function syncDns(): void
    {
        $this->dispatch('notice', ...TimeDns::notice(TimeDns::syncAndRecord()));
    }

    /** „Von Core pflegen lassen“: hand the existing record of the name over to Core */
    public function adoptDns(): void
    {
        $this->dispatch('notice', ...TimeDns::notice(TimeDns::adopt()));
    }

    public function render()
    {
        [$setup, $loadError] = $this->load('/api/client-setup');
        $setup = is_array($setup) ? $setup : null;
        $dns = null;
        $dnsApp = InstalledApp::query()->where('app_id', 'dns')->first();
        if ($setup !== null && trim((string) ($setup['dns_name'] ?? '')) !== '' && $dnsApp !== null) {
            $dns = ['app' => $dnsApp] + TimeDns::sync(false);
        }
        $ad = InstalledApp::query()->where('app_id', 'ad')->first();

        return view('modules.time.client-setup', [
            'setup' => $setup,
            'loadError' => $loadError,
            'dns' => $dns,
            'adApp' => $ad,
        ]);
    }
}
